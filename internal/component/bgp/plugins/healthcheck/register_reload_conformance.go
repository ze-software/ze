// Design: docs/architecture/plugin/plugin-system.md -- reload conformance fixture

package healthcheck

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
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	conformanceHCPluginName     = "bgp-healthcheck"
	conformanceHCTxID           = "conformance-hc-tx"
	conformanceHCMethodCaps     = "ze-plugin-engine:declare-capabilities"
	conformanceHCMethodReady    = "ze-plugin-engine:ready"
	conformanceHCMethodDispatch = "ze-plugin-engine:dispatch-command"
	conformanceHCMethodDispArgs = "ze-plugin-engine:dispatch-command-args"
	conformanceHCMethodEmit     = "ze-plugin-engine:emit-event"
	conformanceHCMethodIssue    = "ze-plugin-engine:report-issue"
	conformanceHCMethodRegMet   = "ze-plugin-engine:register-metrics"
	conformanceHCMethodUpdMet   = "ze-plugin-engine:update-metrics"
	conformanceHCCBConfigure    = "ze-plugin-callback:configure"
	conformanceHCCBShareReg     = "ze-plugin-callback:share-registry"
	conformanceHCCBPostStart    = "ze-plugin-callback:post-startup"
	conformanceHCCBConfigVerify = "ze-plugin-callback:config-verify"
	conformanceHCCBConfigApply  = "ze-plugin-callback:config-apply"
	conformanceHCCBConfigCommit = "ze-plugin-callback:config-committed"
	conformanceHCCBExecCmd      = "ze-plugin-callback:execute-command"
	conformanceHCCBBye          = "ze-plugin-callback:bye"
	conformanceHCCmdBinTrue     = "/bin/true"
	conformanceHCTimeout        = 5 * time.Second

	hcBoolTrue          = "true"
	hcKeyHealthcheck    = "healthcheck"
	hcKeyProbe          = "probe"
	hcKeyGroup          = "group"
	hcKeyCommand        = "command"
	hcKeyInterval       = "interval"
	hcKeyRise           = "rise"
	hcKeyFall           = "fall"
	hcKeyUpMetric       = "up-metric"
	hcKeyDownMetric     = "down-metric"
	hcKeyDisabledMetric = "disabled-metric"
	hcKeyDisable        = "disable"
)

func init() {
	if err := registry.RegisterReloadConformance(conformanceHCPluginName, registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newConformanceHarness(), nil
		},
	}); err != nil {
		panic("BUG: " + conformanceHCPluginName + ": register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootBGP: map[string]any{
			hcKeyHealthcheck: map[string]any{
				hcKeyProbe: map[string]any{
					"probe-a": map[string]any{
						hcKeyGroup:          "svc-a",
						hcKeyCommand:        conformanceHCCmdBinTrue,
						hcKeyInterval:       "3600",
						hcKeyRise:           "2",
						hcKeyFall:           "3",
						hcKeyUpMetric:       "100",
						hcKeyDownMetric:     "1000",
						hcKeyDisabledMetric: "500",
						hcKeyDisable:        hcBoolTrue,
					},
				},
			},
		},
	}
	treeB = map[string]any{
		configRootBGP: map[string]any{
			hcKeyHealthcheck: map[string]any{
				hcKeyProbe: map[string]any{
					"probe-a": map[string]any{
						hcKeyGroup:          "svc-a",
						hcKeyCommand:        conformanceHCCmdBinTrue,
						hcKeyInterval:       "3600",
						hcKeyRise:           "2",
						hcKeyFall:           "3",
						hcKeyUpMetric:       "150",
						hcKeyDownMetric:     "1000",
						hcKeyDisabledMetric: "500",
						hcKeyDisable:        hcBoolTrue,
					},
					"probe-b": map[string]any{
						hcKeyGroup:          "svc-b",
						hcKeyCommand:        conformanceHCCmdBinTrue,
						hcKeyInterval:       "3600",
						hcKeyRise:           "1",
						hcKeyFall:           "2",
						hcKeyUpMetric:       "200",
						hcKeyDownMetric:     "1200",
						hcKeyDisabledMetric: "600",
						hcKeyDisable:        hcBoolTrue,
					},
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceProbeObservation struct {
	Name           string
	Group          string
	Command        string
	Interval       uint32
	Rise           uint32
	Fall           uint32
	UpMetric       uint32
	DownMetric     uint32
	DisabledMetric uint32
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
	h.engineDone <- runHealthcheckPlugin(h.pluginEnd)
}

func (h *conformanceHarness) serveRequests() {
	defer close(h.serveDone)
	for req := range h.mux.Requests() {
		ctx, cancel := context.WithTimeout(context.Background(), conformanceHCTimeout)
		switch req.Method {
		case conformanceHCMethodDispatch, conformanceHCMethodDispArgs:
			_ = h.mux.SendResult(ctx, req.ID, &rpc.DispatchCommandOutput{Status: rpc.StatusDone})
		case conformanceHCMethodEmit:
			_ = h.mux.SendResult(ctx, req.ID, &rpc.EmitEventOutput{Delivered: 1})
		case conformanceHCMethodIssue, conformanceHCMethodRegMet, conformanceHCMethodUpdMet:
			_ = h.mux.SendOK(ctx, req.ID)
		default:
			_ = h.mux.SendError(ctx, req.ID, "unexpected engine request: "+req.Method)
		}
		cancel()
	}
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildEndpointSections(nil, h.prevTree, tree, []string{configRootBGP})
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
		PluginName:      conformanceHCPluginName,
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceHCCBConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("configure: %w", err)
	}
	if err := h.expectOK(ctx, conformanceHCMethodCaps); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceHCCBShareReg, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("share-registry: %w", err)
	}
	if err := h.expectOK(ctx, conformanceHCMethodReady); err != nil {
		return err
	}
	go h.serveRequests() //nolint:gosec // G118: harness server goroutine outlives startup ctx and stops when Close closes h.mux
	if _, err := h.mux.CallRPC(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("runtime-ready: %w", err)
	}
	if _, err := h.mux.CallRPC(ctx, conformanceHCCBPostStart, nil); err != nil {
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
	if _, err := h.mux.CallRPC(ctx, conformanceHCCBConfigCommit, map[string]any{"transaction-id": conformanceHCTxID}); err != nil {
		return fmt.Errorf("config-committed: %w", err)
	}
	h.prevTree = tree
	return nil
}

func (h *conformanceHarness) callVerify(ctx context.Context, sections []rpc.ConfigSection) error {
	raw, err := h.mux.CallRPC(ctx, conformanceHCCBConfigVerify, &rpc.ConfigVerifyInput{Sections: sections})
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
	raw, err := h.mux.CallRPC(ctx, conformanceHCCBConfigApply, input)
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
	ans, err := h.mux.CallAnswer(ctx, conformanceHCCBExecCmd, &rpc.ExecuteCommandInput{
		Serial:  "conformance-show",
		Command: cmdShowHealthcheck,
	})
	if err != nil {
		return nil, fmt.Errorf("execute-command %s: %w", cmdShowHealthcheck, err)
	}
	doc, err := rpc.CollapseAnswer(ans)
	if err != nil {
		return nil, fmt.Errorf("collapse %s: %w", cmdShowHealthcheck, err)
	}
	if ansErr := ans.Err(); ansErr != nil {
		return nil, fmt.Errorf("%s answer error: %w", cmdShowHealthcheck, ansErr)
	}
	if ans.Verdict() == rpc.StatusError {
		return nil, fmt.Errorf("%s verdict error: %s", cmdShowHealthcheck, ans.Message())
	}
	var payload struct {
		Probes []probeRow `json:"probes"`
	}
	if err := json.Unmarshal(doc, &payload); err != nil {
		return nil, fmt.Errorf("unmarshal %s output: %w", cmdShowHealthcheck, err)
	}
	obs := make([]conformanceProbeObservation, 0, len(payload.Probes))
	for _, row := range payload.Probes {
		obs = append(obs, conformanceProbeObservation{
			Name:           row.Name,
			Group:          row.Group,
			Command:        row.Command,
			Interval:       row.Interval,
			Rise:           row.Rise,
			Fall:           row.Fall,
			UpMetric:       row.UpMetric,
			DownMetric:     row.DownMetric,
			DisabledMetric: row.DisabledMetric,
		})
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
			ctx, cancel := context.WithTimeout(context.Background(), conformanceHCTimeout)
			emptyTree := map[string]any{configRootBGP: map[string]any{"healthcheck": map[string]any{}}}
			if err := h.Apply(ctx, emptyTree); err != nil && h.closeErr == nil {
				h.closeErr = err
			}
			_, _ = h.mux.CallRPC(ctx, conformanceHCCBBye, nil) //nolint:errcheck // best-effort graceful shutdown
			cancel()
		}
		_ = h.mux.Close()
		if err := h.engineEnd.Close(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
			if h.closeErr == nil {
				h.closeErr = err
			}
		}
		if h.started {
			<-h.serveDone
		}
		<-h.engineDone
	})
	return h.closeErr
}
