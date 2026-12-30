// Design: docs/architecture/plugin/plugin-system.md -- reload conformance fixture

package filter_remove_private_as

import (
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
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	conformanceFRPATxID           = "conformance-frpa-tx"
	conformanceFRPAMethodCaps     = "ze-plugin-engine:declare-capabilities"
	conformanceFRPAMethodReady    = "ze-plugin-engine:ready"
	conformanceFRPAMethodEmit     = "ze-plugin-engine:emit-event"
	conformanceFRPAMethodIssue    = "ze-plugin-engine:report-issue"
	conformanceFRPAMethodRegMet   = "ze-plugin-engine:register-metrics"
	conformanceFRPAMethodUpdMet   = "ze-plugin-engine:update-metrics"
	conformanceFRPACBConfigure    = "ze-plugin-callback:configure"
	conformanceFRPACBShareReg     = "ze-plugin-callback:share-registry"
	conformanceFRPACBConfigVerify = "ze-plugin-callback:config-verify"
	conformanceFRPACBConfigApply  = "ze-plugin-callback:config-apply"
	conformanceFRPACBConfigCommit = "ze-plugin-callback:config-committed"
	conformanceFRPACBBye          = "ze-plugin-callback:bye"
	conformanceFRPATimeout        = 5 * time.Second
)

func init() {
	if err := registry.RegisterReloadConformance(pluginName, registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newConformanceHarness()
		},
	}); err != nil {
		panic("BUG: " + pluginName + ": register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		policy.RootName: map[string]any{
			filterTypeName: map[string]any{
				"priv-a": map[string]any{},
				"priv-b": map[string]any{"replace-with": removeModePeerASText},
			},
		},
	}
	treeB = map[string]any{
		policy.RootName: map[string]any{
			filterTypeName: map[string]any{
				"priv-a": map[string]any{"replace-with": removeModePeerASText},
				"priv-c": map[string]any{},
			},
		},
	}
	return treeA, treeB
}

type conformanceHarness struct {
	engineEnd  net.Conn
	pluginEnd  net.Conn
	mux        *rpc.MuxConn
	engineDone chan int
	serveDone  chan struct{}
	prevDefs   *map[string]*removePrivateASDef
	prevTree   map[string]any
	started    bool
	closeOnce  sync.Once
	closeErr   error
}

func newConformanceHarness() (*conformanceHarness, error) {
	sdk.HostOwnsSignals()
	prev := defsByName.Load()
	defsByName.Store(nil)
	engineEnd, pluginEnd := net.Pipe()
	h := &conformanceHarness{
		engineEnd:  engineEnd,
		pluginEnd:  pluginEnd,
		mux:        rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		engineDone: make(chan int, 1),
		serveDone:  make(chan struct{}),
		prevDefs:   prev,
	}
	go h.runPlugin()
	return h, nil
}

func (h *conformanceHarness) runPlugin() {
	h.engineDone <- runFilterRemovePrivateAS(h.pluginEnd)
}

func (h *conformanceHarness) serveRequests() {
	defer close(h.serveDone)
	for req := range h.mux.Requests() {
		ctx, cancel := context.WithTimeout(context.Background(), conformanceFRPATimeout)
		switch req.Method {
		case conformanceFRPAMethodEmit:
			_ = h.mux.SendResult(ctx, req.ID, &rpc.EmitEventOutput{Delivered: 1})
		case conformanceFRPAMethodIssue, conformanceFRPAMethodRegMet, conformanceFRPAMethodUpdMet:
			_ = h.mux.SendOK(ctx, req.ID)
		default:
			_ = h.mux.SendError(ctx, req.ID, "unexpected engine request: "+req.Method)
		}
		cancel()
	}
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildEndpointSections(nil, h.prevTree, tree, []string{policy.RootName})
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
		PluginName:      pluginName,
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceFRPACBConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("configure: %w", err)
	}
	if err := h.expectOK(ctx, conformanceFRPAMethodCaps); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceFRPACBShareReg, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("share-registry: %w", err)
	}
	if err := h.expectOK(ctx, conformanceFRPAMethodReady); err != nil {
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
		Sections: []rpc.ConfigDiffSection{{Root: policy.RootName}},
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceFRPACBConfigCommit, map[string]any{"transaction-id": conformanceFRPATxID}); err != nil {
		return fmt.Errorf("config-committed: %w", err)
	}
	h.prevTree = tree
	return nil
}

func (h *conformanceHarness) callVerify(ctx context.Context, sections []rpc.ConfigSection) error {
	raw, err := h.mux.CallRPC(ctx, conformanceFRPACBConfigVerify, &rpc.ConfigVerifyInput{Sections: sections})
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
	raw, err := h.mux.CallRPC(ctx, conformanceFRPACBConfigApply, input)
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
	defsP := defsByName.Load()
	if defsP == nil {
		return nil, fmt.Errorf("%s: definitions not loaded", pluginName)
	}
	defs := *defsP
	names := make([]string, 0, len(defs))
	for name := range defs {
		names = append(names, name)
	}
	slices.Sort(names)
	rows := make([]string, 0, len(names))
	for _, name := range names {
		rows = append(rows, name+"="+defs[name].mode.String())
	}
	return rows, nil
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
		defer defsByName.Store(h.prevDefs)
		if h.started {
			ctx, cancel := context.WithTimeout(context.Background(), conformanceFRPATimeout)
			_, _ = h.mux.CallRPC(ctx, conformanceFRPACBBye, nil) //nolint:errcheck // best-effort graceful shutdown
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
