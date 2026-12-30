// Design: docs/architecture/plugin/plugin-system.md -- reload conformance fixture

package hostname

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	conformanceHostTxID           = "conformance-hostname-tx"
	conformanceHostMethodCaps     = "ze-plugin-engine:declare-capabilities"
	conformanceHostMethodReady    = "ze-plugin-engine:ready"
	conformanceHostMethodIssue    = "ze-plugin-engine:report-issue"
	conformanceHostMethodRegMet   = "ze-plugin-engine:register-metrics"
	conformanceHostMethodUpdMet   = "ze-plugin-engine:update-metrics"
	conformanceHostCBConfigure    = "ze-plugin-callback:configure"
	conformanceHostCBShareReg     = "ze-plugin-callback:share-registry"
	conformanceHostCBConfigVerify = "ze-plugin-callback:config-verify"
	conformanceHostCBConfigApply  = "ze-plugin-callback:config-apply"
	conformanceHostCBConfigCommit = "ze-plugin-callback:config-committed"
	conformanceHostCBBye          = "ze-plugin-callback:bye"
	conformanceHostDomain         = "example.net"
	conformanceHostTimeout        = 5 * time.Second

	capKeyword         = "capability"
	hostnameKeySession = "session"
	hostnameKeyHost    = "host"
	hostnameKeyDomain  = "domain"
)

func init() {
	if err := registry.RegisterReloadConformance(hostnamePluginName, registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newConformanceHarness(), nil
		},
	}); err != nil {
		panic("BUG: " + hostnamePluginName + ": register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootBGP: map[string]any{
			"peer": map[string]any{
				"edge": map[string]any{
					hostnameKeySession: map[string]any{
						capKeyword: map[string]any{
							hostnameCapabilityLeaf: map[string]any{
								hostnameKeyHost:   "router-a",
								hostnameKeyDomain: conformanceHostDomain,
							},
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
					hostnameKeySession: map[string]any{
						capKeyword: map[string]any{
							hostnameCapabilityLeaf: map[string]any{
								hostnameKeyHost:   "router-b",
								hostnameKeyDomain: conformanceHostDomain,
							},
						},
					},
				},
				"core": map[string]any{
					hostnameKeySession: map[string]any{
						capKeyword: map[string]any{
							hostnameCapabilityLeaf: map[string]any{
								hostnameKeyHost:   "core-b",
								hostnameKeyDomain: conformanceHostDomain,
							},
						},
					},
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceCapObservation struct {
	NetworkInstance string
	Code            uint8
	Encoding        rpc.CapEncoding
	Payload         string
	Peers           []string
}

type conformanceHarness struct {
	engineEnd    net.Conn
	pluginEnd    net.Conn
	mux          *rpc.MuxConn
	engineDone   chan int
	serveDone    chan struct{}
	prevTree     map[string]any
	mu           sync.Mutex
	capabilities []rpc.CapabilityDecl
	started      bool
	closeOnce    sync.Once
	closeErr     error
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
	h.engineDone <- runHostnamePlugin(h.pluginEnd)
}

func (h *conformanceHarness) serveRequests() {
	defer close(h.serveDone)
	for req := range h.mux.Requests() {
		ctx, cancel := context.WithTimeout(context.Background(), conformanceHostTimeout)
		switch req.Method {
		case conformanceHostMethodIssue, conformanceHostMethodRegMet, conformanceHostMethodUpdMet:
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
		return nil
	}
	return h.reload(ctx, sections, tree)
}

func (h *conformanceHarness) startup(ctx context.Context, sections []rpc.ConfigSection) error {
	if err := h.expectMethod(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      hostnamePluginName,
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceHostCBConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("configure: %w", err)
	}
	decl, err := h.expectCapabilities(ctx)
	if err != nil {
		return err
	}
	h.setCapabilities(decl.Capabilities)
	if _, err := h.mux.CallRPC(ctx, conformanceHostCBShareReg, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("share-registry: %w", err)
	}
	if err := h.expectOK(ctx, conformanceHostMethodReady); err != nil {
		return err
	}
	go h.serveRequests() //nolint:gosec // G118: harness server goroutine outlives startup ctx and stops when Close closes h.mux
	if _, err := h.mux.CallRPC(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("runtime-ready: %w", err)
	}
	return nil
}

func (h *conformanceHarness) reload(ctx context.Context, sections []rpc.ConfigSection, tree map[string]any) error {
	verifyOut, err := h.callVerify(ctx, sections)
	if err != nil {
		return err
	}
	if err := h.callApply(ctx, &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRootBGP}},
	}); err != nil {
		return err
	}
	if verifyOut.Capabilities != nil {
		h.setCapabilities(verifyOut.Capabilities.Capabilities)
	}
	if _, err := h.mux.CallRPC(ctx, conformanceHostCBConfigCommit, map[string]any{"transaction-id": conformanceHostTxID}); err != nil {
		return fmt.Errorf("config-committed: %w", err)
	}
	h.prevTree = tree
	return nil
}

func (h *conformanceHarness) setCapabilities(decls []rpc.CapabilityDecl) {
	h.mu.Lock()
	defer h.mu.Unlock()
	copied := make([]rpc.CapabilityDecl, len(decls))
	for i, d := range decls {
		d.Peers = slices.Clone(d.Peers)
		copied[i] = d
	}
	h.capabilities = copied
}

func (h *conformanceHarness) callVerify(ctx context.Context, sections []rpc.ConfigSection) (*rpc.ConfigVerifyOutput, error) {
	raw, err := h.mux.CallRPC(ctx, conformanceHostCBConfigVerify, &rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return nil, fmt.Errorf("config-verify: %w", err)
	}
	var out rpc.ConfigVerifyOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("config-verify unmarshal: %w", err)
	}
	if out.Status == rpc.StatusError {
		return nil, fmt.Errorf("config-verify refused: %s", out.Error)
	}
	return &out, nil
}

func (h *conformanceHarness) callApply(ctx context.Context, input *rpc.ConfigApplyInput) error {
	raw, err := h.mux.CallRPC(ctx, conformanceHostCBConfigApply, input)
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
	defer h.mu.Unlock()
	obs := make([]conformanceCapObservation, 0, len(h.capabilities))
	for _, decl := range h.capabilities {
		peers := slices.Clone(decl.Peers)
		slices.Sort(peers)
		obs = append(obs, conformanceCapObservation{
			NetworkInstance: decl.NetworkInstance,
			Code:            decl.Code,
			Encoding:        decl.Encoding,
			Payload:         decl.Payload,
			Peers:           peers,
		})
	}
	slices.SortFunc(obs, func(a, b conformanceCapObservation) int {
		if c := cmp.Compare(a.NetworkInstance, b.NetworkInstance); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Code, b.Code); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Payload, b.Payload); c != 0 {
			return c
		}
		return cmp.Compare(strings.Join(a.Peers, ","), strings.Join(b.Peers, ","))
	})
	return obs, nil
}

func (h *conformanceHarness) expectCapabilities(ctx context.Context) (*rpc.DeclareCapabilitiesInput, error) {
	select {
	case req, ok := <-h.mux.Requests():
		if !ok {
			return nil, fmt.Errorf("waiting for %s: mux closed", conformanceHostMethodCaps)
		}
		if req.Method != conformanceHostMethodCaps {
			return nil, fmt.Errorf("expected %q, got %q", conformanceHostMethodCaps, req.Method)
		}
		var decl rpc.DeclareCapabilitiesInput
		if err := json.Unmarshal(req.Params, &decl); err != nil {
			return nil, fmt.Errorf("unmarshal %s: %w", conformanceHostMethodCaps, err)
		}
		if err := h.mux.SendOK(ctx, req.ID); err != nil {
			return nil, err
		}
		return &decl, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("waiting for %s: %w", conformanceHostMethodCaps, ctx.Err())
	}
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
			ctx, cancel := context.WithTimeout(context.Background(), conformanceHostTimeout)
			_, _ = h.mux.CallRPC(ctx, conformanceHostCBBye, nil) //nolint:errcheck // best-effort graceful shutdown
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
