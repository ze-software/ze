// Design: docs/architecture/plugin/plugin-system.md -- reload conformance fixture

package rpki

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
	conformanceRPKITxID           = "conformance-rpki-tx"
	conformanceRPKIMethodCaps     = "ze-plugin-engine:declare-capabilities"
	conformanceRPKIMethodReady    = "ze-plugin-engine:ready"
	conformanceRPKIMethodDispatch = "ze-plugin-engine:dispatch-command"
	conformanceRPKIMethodDispArgs = "ze-plugin-engine:dispatch-command-args"
	conformanceRPKIMethodEmit     = "ze-plugin-engine:emit-event"
	conformanceRPKIMethodIssue    = "ze-plugin-engine:report-issue"
	conformanceRPKIMethodRegMet   = "ze-plugin-engine:register-metrics"
	conformanceRPKIMethodUpdMet   = "ze-plugin-engine:update-metrics"
	conformanceRPKICBConfigure    = "ze-plugin-callback:configure"
	conformanceRPKICBShareReg     = "ze-plugin-callback:share-registry"
	conformanceRPKICBPostStart    = "ze-plugin-callback:post-startup"
	conformanceRPKICBConfigVerify = "ze-plugin-callback:config-verify"
	conformanceRPKICBConfigApply  = "ze-plugin-callback:config-apply"
	conformanceRPKICBConfigCommit = "ze-plugin-callback:config-committed"
	conformanceRPKICBExecCmd      = "ze-plugin-callback:execute-command"
	conformanceRPKICBBye          = "ze-plugin-callback:bye"
	conformanceRPKIAccept         = "accept"
	conformanceRPKILogOnly        = "log-only"
	conformanceRPKIReject         = "reject"
	conformanceRPKITimeout        = 5 * time.Second
)

func init() {
	if err := registry.RegisterReloadConformance(rpkiPluginName, registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newConformanceHarness(), nil
		},
	}); err != nil {
		panic("BUG: " + rpkiPluginName + ": register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootBGP: map[string]any{
			rpkiKeyRoot: map[string]any{
				"validation-timeout": "30",
				rpkiKeyAction: map[string]any{
					rpkiActionInvalid:  conformanceRPKIReject,
					rpkiActionNotFound: conformanceRPKIAccept,
				},
				"aspa": map[string]any{
					"validation": "false",
					rpkiKeyAction: map[string]any{
						rpkiActionInvalid: conformanceRPKIReject,
						rpkiActionUnknown: conformanceRPKIAccept,
					},
				},
			},
			subjectPeer: map[string]any{
				"peer1": map[string]any{
					"connection": map[string]any{
						"remote": map[string]any{"ip": "10.0.0.1"},
					},
					rpkiKeyRoot: map[string]any{
						rpkiKeyAction: map[string]any{
							rpkiActionInvalid:  conformanceRPKIReject,
							rpkiActionNotFound: conformanceRPKIAccept,
						},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		configRootBGP: map[string]any{
			rpkiKeyRoot: map[string]any{
				"validation-timeout": "60",
				rpkiKeyAction: map[string]any{
					rpkiActionInvalid:  conformanceRPKILogOnly,
					rpkiActionNotFound: conformanceRPKILogOnly,
				},
				"aspa": map[string]any{
					"validation": "true",
					rpkiKeyAction: map[string]any{
						rpkiActionInvalid: conformanceRPKILogOnly,
						rpkiActionUnknown: conformanceRPKILogOnly,
					},
				},
			},
			subjectPeer: map[string]any{
				"peer1": map[string]any{
					"connection": map[string]any{
						"remote": map[string]any{"ip": "10.0.0.1"},
					},
					rpkiKeyRoot: map[string]any{
						rpkiKeyAction: map[string]any{
							rpkiActionInvalid:  conformanceRPKILogOnly,
							rpkiActionNotFound: conformanceRPKILogOnly,
						},
					},
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceResolvedAction struct {
	Action string `json:"action"`
	Source string `json:"source"`
}

type conformanceRPKIPeerAction struct {
	Peer        string                    `json:"peer"`
	Invalid     conformanceResolvedAction `json:"invalid"`
	NotFound    conformanceResolvedAction `json:"not-found"`
	ASPAInvalid conformanceResolvedAction `json:"aspa-invalid"`
	ASPAUnknown conformanceResolvedAction `json:"aspa-unknown"`
}

type conformanceRPKIObservation struct {
	ASPAEnabled bool                        `json:"aspa-enabled"`
	Actions     map[string]string           `json:"actions"`
	PeerActions []conformanceRPKIPeerAction `json:"peer-actions"`
}

type conformanceHarness struct {
	engineEnd  net.Conn
	pluginEnd  net.Conn
	mux        *rpc.MuxConn
	engineDone chan int
	serveDone  chan struct{}
	prevTree   map[string]any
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
	h.engineDone <- runRPKIPlugin(h.pluginEnd)
}

func (h *conformanceHarness) serveRequests() {
	defer close(h.serveDone)
	for req := range h.mux.Requests() {
		ctx, cancel := context.WithTimeout(context.Background(), conformanceRPKITimeout)
		switch req.Method {
		case conformanceRPKIMethodDispatch, conformanceRPKIMethodDispArgs:
			_ = h.mux.SendResult(ctx, req.ID, &rpc.DispatchCommandOutput{
				Status: rpc.StatusDone,
				Data:   json.RawMessage(`{"routes":[],"covered":true}`),
			})
		case conformanceRPKIMethodEmit:
			_ = h.mux.SendResult(ctx, req.ID, &rpc.EmitEventOutput{Delivered: 1})
		case conformanceRPKIMethodIssue, conformanceRPKIMethodRegMet, conformanceRPKIMethodUpdMet:
			_ = h.mux.SendOK(ctx, req.ID)
		default:
			_ = h.mux.SendError(ctx, req.ID, "unexpected engine request: "+req.Method)
		}
		cancel()
	}
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	roots := []string{configRootBGP, instanceRootBGP, configRootPKI, policy.RootName}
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
		PluginName:      rpkiPluginName,
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceRPKICBConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("configure: %w", err)
	}
	if err := h.expectOK(ctx, conformanceRPKIMethodCaps); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceRPKICBShareReg, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("share-registry: %w", err)
	}
	if err := h.expectOK(ctx, conformanceRPKIMethodReady); err != nil {
		return err
	}
	go h.serveRequests() //nolint:gosec // G118: harness server goroutine outlives startup ctx and stops when Close closes h.mux
	if _, err := h.mux.CallRPC(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("runtime-ready: %w", err)
	}
	if _, err := h.mux.CallRPC(ctx, conformanceRPKICBPostStart, nil); err != nil {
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
	if _, err := h.mux.CallRPC(ctx, conformanceRPKICBConfigCommit, map[string]any{"transaction-id": conformanceRPKITxID}); err != nil {
		return fmt.Errorf("config-committed: %w", err)
	}
	h.prevTree = tree
	return nil
}

func (h *conformanceHarness) callVerify(ctx context.Context, sections []rpc.ConfigSection) error {
	raw, err := h.mux.CallRPC(ctx, conformanceRPKICBConfigVerify, &rpc.ConfigVerifyInput{Sections: sections})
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
	raw, err := h.mux.CallRPC(ctx, conformanceRPKICBConfigApply, input)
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
	ans, err := h.mux.CallAnswer(ctx, conformanceRPKICBExecCmd, &rpc.ExecuteCommandInput{
		Serial:  "conformance-show-rpki",
		Command: commandShowRPKI,
	})
	if err != nil {
		return nil, fmt.Errorf("execute-command %s: %w", commandShowRPKI, err)
	}
	doc, err := rpc.CollapseAnswer(ans)
	if err != nil {
		return nil, fmt.Errorf("collapse %s: %w", commandShowRPKI, err)
	}
	if ansErr := ans.Err(); ansErr != nil {
		return nil, fmt.Errorf("%s answer error: %w", commandShowRPKI, ansErr)
	}
	if ans.Verdict() == rpc.StatusError {
		return nil, fmt.Errorf("%s verdict error: %s", commandShowRPKI, ans.Message())
	}
	var obs conformanceRPKIObservation
	if err := json.Unmarshal(doc, &obs); err != nil {
		return nil, fmt.Errorf("unmarshal %s output: %w", commandShowRPKI, err)
	}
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
			ctx, cancel := context.WithTimeout(context.Background(), conformanceRPKITimeout)
			_, _ = h.mux.CallRPC(ctx, conformanceRPKICBBye, nil) //nolint:errcheck // best-effort graceful shutdown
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
