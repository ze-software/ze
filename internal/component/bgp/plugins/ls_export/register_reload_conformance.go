// Design: docs/architecture/plugin/plugin-system.md -- reload conformance fixture

package ls_export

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
	"github.com/ze-software/ze/pkg/ze"
)

const (
	conformanceLSTxID           = "conformance-ls-export-tx"
	conformanceLSMethodCaps     = "ze-plugin-engine:declare-capabilities"
	conformanceLSMethodReady    = "ze-plugin-engine:ready"
	conformanceLSMethodIssue    = "ze-plugin-engine:report-issue"
	conformanceLSMethodRegMet   = "ze-plugin-engine:register-metrics"
	conformanceLSMethodUpdMet   = "ze-plugin-engine:update-metrics"
	conformanceLSCBConfigure    = "ze-plugin-callback:configure"
	conformanceLSCBShareReg     = "ze-plugin-callback:share-registry"
	conformanceLSCBPostStart    = "ze-plugin-callback:post-startup"
	conformanceLSCBConfigVerify = "ze-plugin-callback:config-verify"
	conformanceLSCBConfigApply  = "ze-plugin-callback:config-apply"
	conformanceLSCBConfigCommit = "ze-plugin-callback:config-committed"
	conformanceLSCBBye          = "ze-plugin-callback:bye"
	conformanceLSSourceBGPEPE   = "bgp-epe"
	conformanceLSTimeout        = 5 * time.Second
)

const (
	lsExportKeySource         = "source"
	lsExportKeyProtocolID     = "protocol-id"
	lsExportKeyNativeInstance = "native-instance"
	lsExportKeyNativeArea     = "native-area"
	lsExportKeyInstanceID     = "instance-id"
)

func init() {
	if err := registry.RegisterReloadConformance(exporterName, registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newConformanceHarness(), nil
		},
	}); err != nil {
		panic("BUG: " + exporterName + ": register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"bgp": map[string]any{
			"ls-export": map[string]any{
				"domain": map[string]any{
					"domain-a": map[string]any{
						lsExportKeySource:         conformanceLSSourceBGPEPE,
						lsExportKeyProtocolID:     "7",
						lsExportKeyNativeInstance: "10",
						lsExportKeyNativeArea:     "0",
						lsExportKeyInstanceID:     "1001",
					},
				},
			},
		},
	}
	treeB = map[string]any{
		"bgp": map[string]any{
			"ls-export": map[string]any{
				"domain": map[string]any{
					"domain-b1": map[string]any{
						lsExportKeySource:         conformanceLSSourceBGPEPE,
						lsExportKeyProtocolID:     "7",
						lsExportKeyNativeInstance: "10",
						lsExportKeyNativeArea:     "0",
						lsExportKeyInstanceID:     "2001",
					},
					"domain-b2": map[string]any{
						lsExportKeySource:         conformanceLSSourceBGPEPE,
						lsExportKeyProtocolID:     "7",
						lsExportKeyNativeInstance: "20",
						lsExportKeyNativeArea:     "1",
						lsExportKeyInstanceID:     "2002",
					},
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceDomainObservation struct {
	Source         string
	Protocol       uint8
	NativeInstance uint64
	NativeArea     uint32
	InstanceID     uint64
}

type conformanceEventBus struct{}

func (conformanceEventBus) Emit(string, string, any) (int, error)      { return 0, nil }
func (conformanceEventBus) Subscribe(string, string, func(any)) func() { return func() {} }

type conformanceHarness struct {
	engineEnd  net.Conn
	pluginEnd  net.Conn
	mux        *rpc.MuxConn
	engineDone chan int
	serveDone  chan struct{}
	prevBus    ze.EventBus
	prevTree   map[string]any
	exporterMu sync.Mutex
	exporter   *topologyExporter
	started    bool
	closeOnce  sync.Once
	closeErr   error
}

func newConformanceHarness() *conformanceHarness {
	sdk.HostOwnsSignals()
	prevBus := registry.GetEventBus()
	registry.SetEventBus(conformanceEventBus{})
	engineEnd, pluginEnd := net.Pipe()
	h := &conformanceHarness{
		engineEnd:  engineEnd,
		pluginEnd:  pluginEnd,
		mux:        rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		engineDone: make(chan int, 1),
		serveDone:  make(chan struct{}),
		prevBus:    prevBus,
	}
	go h.runPlugin()
	return h
}

func (h *conformanceHarness) onStart(exp *topologyExporter) {
	h.exporterMu.Lock()
	h.exporter = exp
	h.exporterMu.Unlock()
}

func (h *conformanceHarness) runPlugin() {
	h.engineDone <- runTopologyExporterObserved(h.pluginEnd, h.onStart)
}

func (h *conformanceHarness) serveRequests() {
	defer close(h.serveDone)
	for req := range h.mux.Requests() {
		ctx, cancel := context.WithTimeout(context.Background(), conformanceLSTimeout)
		switch req.Method {
		case conformanceLSMethodIssue, conformanceLSMethodRegMet, conformanceLSMethodUpdMet:
			_ = h.mux.SendOK(ctx, req.ID)
		default:
			_ = h.mux.SendError(ctx, req.ID, "unexpected engine request: "+req.Method)
		}
		cancel()
	}
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildEndpointSections(nil, h.prevTree, tree, []string{exporterConfigRoot})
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
		PluginName:      exporterName,
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceLSCBConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("configure: %w", err)
	}
	if err := h.expectOK(ctx, conformanceLSMethodCaps); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceLSCBShareReg, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("share-registry: %w", err)
	}
	if err := h.expectOK(ctx, conformanceLSMethodReady); err != nil {
		return err
	}
	go h.serveRequests() //nolint:gosec // G118: harness server goroutine outlives startup ctx and stops when Close closes h.mux
	if _, err := h.mux.CallRPC(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("runtime-ready: %w", err)
	}
	if _, err := h.mux.CallRPC(ctx, conformanceLSCBPostStart, nil); err != nil {
		return fmt.Errorf("post-startup: %w", err)
	}
	return nil
}

func (h *conformanceHarness) reload(ctx context.Context, sections []rpc.ConfigSection, tree map[string]any) error {
	if err := h.callVerify(ctx, sections); err != nil {
		return err
	}
	if err := h.callApply(ctx, &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: exporterConfigRoot}},
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceLSCBConfigCommit, map[string]any{"transaction-id": conformanceLSTxID}); err != nil {
		return fmt.Errorf("config-committed: %w", err)
	}
	h.prevTree = tree
	return nil
}

func (h *conformanceHarness) callVerify(ctx context.Context, sections []rpc.ConfigSection) error {
	raw, err := h.mux.CallRPC(ctx, conformanceLSCBConfigVerify, &rpc.ConfigVerifyInput{Sections: sections})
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
	raw, err := h.mux.CallRPC(ctx, conformanceLSCBConfigApply, input)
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
	h.exporterMu.Lock()
	exp := h.exporter
	h.exporterMu.Unlock()
	if exp == nil {
		return nil, fmt.Errorf("%s: exporter not started", exporterName)
	}
	exp.mu.Lock()
	enabled := exp.config.enabled
	obs := make([]conformanceDomainObservation, 0, len(exp.config.domains))
	for k, id := range exp.config.domains {
		obs = append(obs, conformanceDomainObservation{
			Source:         k.source,
			Protocol:       uint8(k.domain.Protocol),
			NativeInstance: k.domain.Instance,
			NativeArea:     k.domain.Area,
			InstanceID:     id,
		})
	}
	exp.mu.Unlock()
	slices.SortFunc(obs, func(a, b conformanceDomainObservation) int {
		if c := cmp.Compare(a.Source, b.Source); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Protocol, b.Protocol); c != 0 {
			return c
		}
		if c := cmp.Compare(a.NativeInstance, b.NativeInstance); c != 0 {
			return c
		}
		if c := cmp.Compare(a.NativeArea, b.NativeArea); c != 0 {
			return c
		}
		return cmp.Compare(a.InstanceID, b.InstanceID)
	})
	return struct {
		Enabled bool
		Domains []conformanceDomainObservation
	}{
		Enabled: enabled,
		Domains: obs,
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
		defer registry.SetEventBus(h.prevBus)
		if h.started {
			ctx, cancel := context.WithTimeout(context.Background(), conformanceLSTimeout)
			_, _ = h.mux.CallRPC(ctx, conformanceLSCBBye, nil) //nolint:errcheck // best-effort graceful shutdown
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
