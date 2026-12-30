// Design: docs/architecture/plugin/plugin-system.md -- reload conformance fixture

package rs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	conformanceRSTxID           = "conformance-rs-tx"
	conformanceRSMethodCaps     = "ze-plugin-engine:declare-capabilities"
	conformanceRSMethodReady    = "ze-plugin-engine:ready"
	conformanceRSMethodDispatch = "ze-plugin-engine:dispatch-command"
	conformanceRSMethodDispArgs = "ze-plugin-engine:dispatch-command-args"
	conformanceRSMethodEmit     = "ze-plugin-engine:emit-event"
	conformanceRSMethodIssue    = "ze-plugin-engine:report-issue"
	conformanceRSMethodRegMet   = "ze-plugin-engine:register-metrics"
	conformanceRSMethodUpdMet   = "ze-plugin-engine:update-metrics"
	conformanceRSCBConfigure    = "ze-plugin-callback:configure"
	conformanceRSCBShareReg     = "ze-plugin-callback:share-registry"
	conformanceRSCBPostStart    = "ze-plugin-callback:post-startup"
	conformanceRSCBConfigVerify = "ze-plugin-callback:config-verify"
	conformanceRSCBConfigApply  = "ze-plugin-callback:config-apply"
	conformanceRSCBConfigCommit = "ze-plugin-callback:config-committed"
	conformanceRSCBExecCmd      = "ze-plugin-callback:execute-command"
	conformanceRSCBBye          = "ze-plugin-callback:bye"
	conformanceRSTimeout        = 5 * time.Second
)

func init() {
	if err := registry.RegisterReloadConformance(rsPluginName, registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newConformanceHarness(), nil
		},
	}); err != nil {
		panic("BUG: " + rsPluginName + ": register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootBGP: map[string]any{
			"route-server": map[string]any{
				"worker-queue-size": "1024",
			},
			tokenPeer: map[string]any{
				"client-a": map[string]any{
					rsClientLeaf: sessionFactTrue,
				},
			},
		},
	}
	treeB = map[string]any{
		configRootBGP: map[string]any{
			"route-server": map[string]any{
				"worker-queue-size": "2048",
			},
			tokenPeer: map[string]any{
				"client-a": map[string]any{
					rsClientLeaf: sessionFactTrue,
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceRSObservation struct {
	Running        bool
	PeersTotal     int
	PeersUp        int
	PeersDown      int
	WorkerChanSize int
}

type conformanceHarness struct {
	engineEnd  net.Conn
	pluginEnd  net.Conn
	mux        *rpc.MuxConn
	engineDone chan int
	serveDone  chan struct{}
	prevTree   map[string]any
	hostMu     sync.Mutex
	host       *rsHost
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

func (h *conformanceHarness) onStart(host *rsHost) {
	h.hostMu.Lock()
	h.host = host
	h.hostMu.Unlock()
}

func (h *conformanceHarness) runPlugin() {
	h.engineDone <- runRouteServerObserved(h.pluginEnd, h.onStart)
}

func (h *conformanceHarness) serveRequests() {
	defer close(h.serveDone)
	for req := range h.mux.Requests() {
		ctx, cancel := context.WithTimeout(context.Background(), conformanceRSTimeout)
		switch req.Method {
		case conformanceRSMethodDispatch, conformanceRSMethodDispArgs:
			_ = h.mux.SendResult(ctx, req.ID, &rpc.DispatchCommandOutput{Status: rpc.StatusDone})
		case conformanceRSMethodEmit:
			_ = h.mux.SendResult(ctx, req.ID, &rpc.EmitEventOutput{Delivered: 1})
		case conformanceRSMethodIssue, conformanceRSMethodRegMet, conformanceRSMethodUpdMet:
			_ = h.mux.SendOK(ctx, req.ID)
		default:
			_ = h.mux.SendError(ctx, req.ID, "unexpected engine request: "+req.Method)
		}
		cancel()
	}
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	roots := []string{configRootBGP, instanceRootBGP, policy.RootName}
	sections, err := config.BuildEndpointSections(nil, h.prevTree, tree, roots)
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
		PluginName:      rsPluginName,
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceRSCBConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("configure: %w", err)
	}
	if err := h.expectOK(ctx, conformanceRSMethodCaps); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceRSCBShareReg, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("share-registry: %w", err)
	}
	if err := h.expectOK(ctx, conformanceRSMethodReady); err != nil {
		return err
	}
	go h.serveRequests() //nolint:gosec // G118: harness server goroutine outlives startup ctx and stops when Close closes h.mux
	if _, err := h.mux.CallRPC(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("runtime-ready: %w", err)
	}
	if _, err := h.mux.CallRPC(ctx, conformanceRSCBPostStart, nil); err != nil {
		return fmt.Errorf("post-startup: %w", err)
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
	if _, err := h.mux.CallRPC(ctx, conformanceRSCBConfigCommit, map[string]any{"transaction-id": conformanceRSTxID}); err != nil {
		return fmt.Errorf("config-committed: %w", err)
	}
	h.prevTree = tree
	return nil
}

func (h *conformanceHarness) callVerify(ctx context.Context, sections []rpc.ConfigSection) error {
	raw, err := h.mux.CallRPC(ctx, conformanceRSCBConfigVerify, &rpc.ConfigVerifyInput{Sections: sections})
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
	raw, err := h.mux.CallRPC(ctx, conformanceRSCBConfigApply, input)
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

func (h *conformanceHarness) Observe(ctx context.Context) (any, error) {
	ans, err := h.mux.CallAnswer(ctx, conformanceRSCBExecCmd, &rpc.ExecuteCommandInput{
		Serial:  "conformance-show-rs",
		Command: cmdShowBGPRS,
		Pipe:    []rpc.PipeOperation{{Name: pipeOpStatus}},
	})
	if err != nil {
		return nil, fmt.Errorf("execute-command %s: %w", cmdShowBGPRS, err)
	}
	doc, err := rpc.CollapseAnswer(ans)
	if err != nil {
		return nil, fmt.Errorf("collapse %s: %w", cmdShowBGPRS, err)
	}
	if ansErr := ans.Err(); ansErr != nil {
		return nil, fmt.Errorf("%s answer error: %w", cmdShowBGPRS, ansErr)
	}
	if ans.Verdict() == rpc.StatusError {
		return nil, fmt.Errorf("%s verdict error: %s", cmdShowBGPRS, ans.Message())
	}
	var payload struct {
		Running    bool `json:"running"`
		PeersTotal int  `json:"peers-total"`
		PeersUp    int  `json:"peers-up"`
		PeersDown  int  `json:"peers-down"`
	}
	if err := json.Unmarshal(doc, &payload); err != nil {
		return nil, fmt.Errorf("unmarshal %s output: %w", cmdShowBGPRS, err)
	}
	h.hostMu.Lock()
	host := h.host
	h.hostMu.Unlock()
	if host == nil {
		return nil, fmt.Errorf("%s: host not started", rsPluginName)
	}
	chanSize := host.forInstance("").workers.chanSize()
	return conformanceRSObservation{
		Running:        payload.Running,
		PeersTotal:     payload.PeersTotal,
		PeersUp:        payload.PeersUp,
		PeersDown:      payload.PeersDown,
		WorkerChanSize: chanSize,
	}, nil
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
			ctx, cancel := context.WithTimeout(context.Background(), conformanceRSTimeout)
			_, _ = h.mux.CallRPC(ctx, conformanceRSCBBye, nil) //nolint:errcheck // best-effort graceful shutdown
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
