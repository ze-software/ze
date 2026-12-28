// Design: docs/architecture/ldp/mpls-ldp.md -- LDP reload conformance fixture
// Related: register.go -- LDP plugin registration and callbacks
// Related: discovery_manager.go -- dynamic discovery interface reconciliation

package ldp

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
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	conformanceCallbackConfigVerify = "ze-plugin-callback:config-verify"
	conformanceCallbackConfigApply  = "ze-plugin-callback:config-apply"
	conformanceCallbackConfigCommit = "ze-plugin-callback:config-committed"
	conformanceCallbackConfigure    = "ze-plugin-callback:configure"
	conformanceCallbackShareReg     = "ze-plugin-callback:share-registry"
	conformanceCallbackExecCmd      = "ze-plugin-callback:execute-command"
)

func init() {
	if err := registry.RegisterReloadConformance(pluginName, registry.ReloadConformanceFixture{
		Trees:      conformanceTrees,
		NewHarness: newConformanceHarness,
	}); err != nil {
		panic("BUG: ldp: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (map[string]any, map[string]any) {
	treeA := map[string]any{
		configRoot: map[string]any{
			"lsr-id":          "10.0.0.1",
			"hello-interval":  "5",
			"hello-hold-time": "15",
			"keepalive-time":  "30",
			"hop-count-max":   "254",
			"interfaces":      []any{"eth0"},
		},
	}
	treeB := map[string]any{
		configRoot: map[string]any{
			"lsr-id":          "10.0.0.1",
			"hello-interval":  "10",
			"hello-hold-time": "30",
			"keepalive-time":  "45",
			"hop-count-max":   "128",
			"interfaces":      []any{"eth0", "eth1"},
		},
	}
	return treeA, treeB
}

type conformanceDiscoveryTracker struct {
	mu      sync.Mutex
	active  map[string]struct{}
	changed chan struct{}
	wg      sync.WaitGroup
}

func newConformanceDiscoveryTracker() *conformanceDiscoveryTracker {
	return &conformanceDiscoveryTracker{
		active:  make(map[string]struct{}),
		changed: make(chan struct{}, 16),
	}
}

func (t *conformanceDiscoveryTracker) notify() {
	select {
	case t.changed <- struct{}{}:
	default:
	}
}

func (t *conformanceDiscoveryTracker) start(ifctx context.Context, ifName string, _ ldpConfig) {
	t.wg.Add(1)
	defer t.wg.Done()

	t.mu.Lock()
	t.active[ifName] = struct{}{}
	t.mu.Unlock()
	t.notify()

	<-ifctx.Done()

	t.mu.Lock()
	delete(t.active, ifName)
	t.mu.Unlock()
	t.notify()
}

func (t *conformanceDiscoveryTracker) waitAndSnapshot(ctx context.Context, want []string) ([]string, error) {
	for {
		t.mu.Lock()
		got := slices.Sorted(maps.Keys(t.active))
		t.mu.Unlock()
		if slices.Equal(got, want) {
			return got, nil
		}
		select {
		case <-t.changed:
		case <-ctx.Done():
			return got, fmt.Errorf("ldp discovery tracker did not converge to %v (got %v): %w", want, got, ctx.Err())
		}
	}
}

type conformanceBindingRow struct {
	FEC       string `json:"fec"`
	Label     uint32 `json:"label"`
	Direction string `json:"direction"`
	PeerAddr  string `json:"peer-address,omitempty"`
}

type conformanceObservedState struct {
	LSRID             string
	HelloInterval     time.Duration
	HelloHoldTime     time.Duration
	KeepaliveTime     time.Duration
	HopCountMax       uint8
	DiscoveryIfaces   []string
	ConfiguredIfaces  []string
	LocalLabelBinding []conformanceBindingRow
}

type conformanceHarness struct {
	ctx        context.Context
	cancel     context.CancelFunc
	lib        *LIB
	adjTable   *AdjacencyTable
	tracker    *conformanceDiscoveryTracker
	pluginEnd  net.Conn
	engineEnd  net.Conn
	mux        *rpc.MuxConn
	serveDone  chan struct{}
	pluginDone chan struct{}
	seen       chan string

	mgrMu        sync.Mutex
	activeCfg    ldpConfig
	pendingCfg   ldpConfig
	havePending  bool
	discoveryMgr *discoveryManager

	started bool
	closed  bool
}

func newConformanceHarness() (registry.ReloadConformanceHarness, error) {
	ctx, cancel := context.WithCancel(context.Background())
	pluginEnd, engineEnd := net.Pipe()
	h := &conformanceHarness{
		ctx:        ctx,
		cancel:     cancel,
		lib:        newLIB(),
		adjTable:   newAdjacencyTable(),
		tracker:    newConformanceDiscoveryTracker(),
		pluginEnd:  pluginEnd,
		engineEnd:  engineEnd,
		mux:        rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		serveDone:  make(chan struct{}),
		pluginDone: make(chan struct{}),
		seen:       make(chan string, 32),
	}
	go h.serveEngine()
	go h.runPlugin()

	if err := h.waitRequest(ctx, rpc.MethodDeclareRegistration); err != nil {
		_ = h.Close() //nolint:errcheck // best-effort cleanup after handshake failure
		return nil, err
	}
	return h, nil
}

func (h *conformanceHarness) runPlugin() {
	defer close(h.pluginDone)
	p := sdk.NewWithConn(pluginName, h.pluginEnd)
	defer func() { _ = p.Close() }() //nolint:errcheck // shutdown cleanup

	log := logger()
	var sessionsMu sync.Mutex
	sessions := make(map[string]*Session)

	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		cfg, err := parseLDPConfig(sections)
		if err != nil {
			return err
		}
		h.mgrMu.Lock()
		h.pendingCfg = cfg
		h.havePending = true
		h.mgrMu.Unlock()
		return nil
	})
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		cfg, err := parseLDPConfig(sections)
		if err != nil {
			return err
		}
		h.mgrMu.Lock()
		h.activeCfg = cfg
		h.mgrMu.Unlock()
		return nil
	})
	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		h.mgrMu.Lock()
		if h.havePending {
			h.activeCfg = h.pendingCfg
			h.havePending = false
		}
		cfg := h.activeCfg
		mgr := h.discoveryMgr
		h.mgrMu.Unlock()
		if mgr != nil {
			mgr.reconcile(cfg)
		}
		return nil
	})
	p.OnStarted(func(startCtx context.Context) error {
		h.mgrMu.Lock()
		cfg := h.activeCfg
		h.mgrMu.Unlock()
		if !cfg.LSRID.IsValid() {
			return nil
		}
		labelFIB := newLDPFIBWithBindingEmitter(nil, log, nil)
		for _, fec := range localFECs(cfg.LSRID, nil) {
			lb, err := h.lib.EnsureLocal(fec)
			if err != nil {
				continue
			}
			labelFIB.programPop(fec, lb.Label)
		}
		mgr := newDiscoveryManager(startCtx, log, h.tracker.start)
		h.mgrMu.Lock()
		h.discoveryMgr = mgr
		h.mgrMu.Unlock()
		mgr.reconcile(cfg)
		return nil
	})
	p.OnExecuteCommand(func(_, command string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
		switch command {
		case "show ldp neighbor":
			return rpc.StatusDone, showNeighbors(h.adjTable, sessions, &sessionsMu), nil
		case "show ldp binding":
			return rpc.StatusDone, showBindings(h.lib), nil
		default:
			return rpc.StatusError, "", opererr.New(
				"unknown command: "+command,
				"ldp handles only show ldp neighbor and show ldp binding",
				"run show ldp neighbor or show ldp binding",
			)
		}
	})

	_ = p.Run(h.ctx, &sdk.Registration{ //nolint:errcheck // loop exits on transport shutdown
		WantsConfig:  []string{configRoot},
		VerifyBudget: 1,
		ApplyBudget:  1,
		Commands:     commandDecls(),
		Sends:        ldpSends(),
		Receives:     ldpReceives(),
	})
}

func (h *conformanceHarness) serveEngine() {
	defer close(h.serveDone)
	for {
		select {
		case <-h.ctx.Done():
			return
		case req, ok := <-h.mux.Requests():
			if !ok {
				return
			}
			if req == nil {
				return
			}
			switch req.Method {
			case rpc.MethodStateIncrement:
				_ = h.mux.SendResult(h.ctx, req.ID, rpc.StateOutput{Status: rpc.StateOK, Value: 1}) //nolint:errcheck // transport shuts down with ctx
			case rpc.MethodStateGet:
				_ = h.mux.SendResult(h.ctx, req.ID, rpc.StateOutput{Status: rpc.StateAbsent}) //nolint:errcheck // transport shuts down with ctx
			case rpc.MethodDeclareRegistration:
				_ = h.mux.SendResult(h.ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}) //nolint:errcheck // transport shuts down with ctx
			default:
				_ = h.mux.SendOK(h.ctx, req.ID) //nolint:errcheck // transport shuts down with ctx
			}
			select {
			case h.seen <- req.Method:
			default:
			}
		}
	}
}

func (h *conformanceHarness) waitRequest(ctx context.Context, method string) error {
	for {
		select {
		case got := <-h.seen:
			if got == method {
				return nil
			}
		case <-ctx.Done():
			return fmt.Errorf("ldp conformance waiting for %s: %w", method, ctx.Err())
		}
	}
}

func (h *conformanceHarness) callRPC(ctx context.Context, method string, input any) error {
	raw, err := h.mux.CallRPC(ctx, method, input)
	if err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	if len(raw) == 0 {
		return nil
	}
	var status struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(raw, &status); err != nil {
		return fmt.Errorf("%s decode reply: %w", method, err)
	}
	if status.Status == rpc.StatusError {
		return errors.New(status.Error)
	}
	return nil
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildPluginConfigSections(tree, []string{configRoot})
	if err != nil {
		return fmt.Errorf("ldp build sections: %w", err)
	}
	if !h.started {
		if err := h.callRPC(ctx, conformanceCallbackConfigure, rpc.ConfigureInput{Sections: sections}); err != nil {
			return err
		}
		if err := h.waitRequest(ctx, "ze-plugin-engine:declare-capabilities"); err != nil {
			return err
		}
		if err := h.callRPC(ctx, conformanceCallbackShareReg, rpc.ShareRegistryInput{}); err != nil {
			return err
		}
		if err := h.waitRequest(ctx, "ze-plugin-engine:ready"); err != nil {
			return err
		}
		if err := h.callRPC(ctx, conformanceCallbackConfigCommit, map[string]string{"transaction-id": "startup"}); err != nil {
			return err
		}
		h.started = true
		return nil
	}

	if err := h.callRPC(ctx, conformanceCallbackConfigVerify, rpc.ConfigVerifyInput{Sections: sections}); err != nil {
		return err
	}
	diffs := make([]rpc.ConfigDiffSection, 0, len(sections))
	for _, s := range sections {
		diffs = append(diffs, rpc.ConfigDiffSection{Root: s.Root, Changed: s.Data})
	}
	if err := h.callRPC(ctx, conformanceCallbackConfigApply, rpc.ConfigApplyInput{Sections: diffs}); err != nil {
		return err
	}
	return h.callRPC(ctx, conformanceCallbackConfigCommit, map[string]string{"transaction-id": "reload"})
}

func (h *conformanceHarness) Observe(ctx context.Context) (any, error) {
	h.mgrMu.Lock()
	cfg := h.activeCfg
	h.mgrMu.Unlock()

	wantIfaces := slices.Clone(cfg.Interfaces)
	slices.Sort(wantIfaces)
	if len(wantIfaces) == 0 {
		wantIfaces = []string{""}
	}
	discIfaces, err := h.tracker.waitAndSnapshot(ctx, wantIfaces)
	if err != nil {
		return nil, err
	}

	answer, err := h.mux.CallAnswer(ctx, conformanceCallbackExecCmd, rpc.ExecuteCommandInput{
		Serial:  "conformance",
		Command: "show ldp binding",
	})
	if err != nil {
		return nil, fmt.Errorf("ldp show command: %w", err)
	}
	var doc json.RawMessage
	for record := range answer.Records {
		doc = record.Item
	}
	if err := answer.Err(); err != nil {
		return nil, fmt.Errorf("ldp show answer: %w", err)
	}
	var bindings []conformanceBindingRow
	if len(doc) > 0 {
		if err := json.Unmarshal(doc, &bindings); err != nil {
			return nil, fmt.Errorf("ldp decode show bindings: %w", err)
		}
	}
	slices.SortFunc(bindings, func(a, b conformanceBindingRow) int {
		if c := cmp.Compare(a.Direction, b.Direction); c != 0 {
			return c
		}
		if c := cmp.Compare(a.FEC, b.FEC); c != 0 {
			return c
		}
		return cmp.Compare(a.Label, b.Label)
	})

	lsrID := ""
	if cfg.LSRID.IsValid() {
		lsrID = cfg.LSRID.String()
	}
	return conformanceObservedState{
		LSRID:             lsrID,
		HelloInterval:     cfg.HelloInterval,
		HelloHoldTime:     cfg.HelloHoldTime,
		KeepaliveTime:     cfg.KeepaliveTime,
		HopCountMax:       cfg.HopCountMax,
		DiscoveryIfaces:   discIfaces,
		ConfiguredIfaces:  wantIfaces,
		LocalLabelBinding: bindings,
	}, nil
}

func (h *conformanceHarness) Close() error {
	if h.closed {
		return nil
	}
	h.closed = true
	h.mgrMu.Lock()
	mgr := h.discoveryMgr
	h.mgrMu.Unlock()
	if mgr != nil {
		mgr.stopAll()
	}
	h.cancel()
	_ = h.mux.Close()       //nolint:errcheck // best-effort transport close
	_ = h.engineEnd.Close() //nolint:errcheck // best-effort pipe close
	_ = h.pluginEnd.Close() //nolint:errcheck // best-effort pipe close
	<-h.serveDone
	<-h.pluginDone
	h.tracker.wg.Wait()
	return nil
}
