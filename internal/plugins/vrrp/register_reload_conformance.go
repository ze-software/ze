// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- VRRP reload conformance fixture
// Related: register.go -- VRRP plugin registration and callbacks
// Related: engine.go -- VRRP instance manager and platform seams

package vrrp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/plugins/vrrp/fsm"
	"github.com/ze-software/ze/internal/plugins/vrrp/transport"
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
		panic("BUG: vrrp: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (map[string]any, map[string]any) {
	const (
		keyEthernet    = "ethernet"
		keyAdvInterval = "advertisement-interval"
		keyVirtualAddr = "virtual-address"
	)
	treeA := map[string]any{
		configRoot: map[string]any{
			keyEthernet: map[string]any{
				"eth0": map[string]any{
					"unit": map[string]any{
						"0": map[string]any{
							FamilyIPv4: map[string]any{
								acceptFilterOwner: map[string]any{
									columnGroup: map[string]any{
										"gw-a": map[string]any{
											columnVRID:     "10",
											columnPriority: "110",
											keyAdvInterval: "1000",
											keyVirtualAddr: []any{"192.0.2.1"},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}
	treeB := map[string]any{
		configRoot: map[string]any{
			keyEthernet: map[string]any{
				"eth0": map[string]any{
					"unit": map[string]any{
						"0": map[string]any{
							FamilyIPv4: map[string]any{
								acceptFilterOwner: map[string]any{
									columnGroup: map[string]any{
										"gw-a": map[string]any{
											columnVRID:     "10",
											columnPriority: "150",
											keyAdvInterval: "500",
											keyVirtualAddr: []any{"192.0.2.1"},
										},
										"gw-b": map[string]any{
											columnVRID:     "20",
											columnPriority: "120",
											keyAdvInterval: "1000",
											keyVirtualAddr: []any{"198.51.100.1"},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceVRRPPlatform struct {
	mu      sync.Mutex
	devices map[string]string
	ifindex map[string]int
	live    map[transport.InstanceKey]string
}

func newConformanceVRRPPlatform() *conformanceVRRPPlatform {
	return &conformanceVRRPPlatform{
		devices: make(map[string]string),
		ifindex: make(map[string]int),
		live:    make(map[transport.InstanceKey]string),
	}
}

func (p *conformanceVRRPPlatform) platform() enginePlatform {
	return enginePlatform{
		openInstance: func(spec transport.InstanceSpec) (transport.InstanceKey, error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			key := transport.InstanceKey{Interface: spec.Parent, VRID: spec.VRID, Family: spec.Family}
			p.live[key] = spec.MacvlanDevice
			return key, nil
		},
		closeInstance: func(key transport.InstanceKey) error {
			p.mu.Lock()
			defer p.mu.Unlock()
			delete(p.live, key)
			return nil
		},
		createMacvlan: func(dev, _, owner string, _ [6]byte) error {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.devices[dev] = owner
			return nil
		},
		deleteMacvlan: func(_, dev string) {
			p.mu.Lock()
			defer p.mu.Unlock()
			delete(p.devices, dev)
		},
		applyDataplane:    func(string, string, string) error { return nil },
		reassertDataplane: func(string, string, string) {},
		revertDataplane:   func(string, string, string) {},
		parentIfindex: func(parent string) (int, error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			if idx, ok := p.ifindex[parent]; ok {
				return idx, nil
			}
			idx := 2 + len(p.ifindex)
			p.ifindex[parent] = idx
			return idx, nil
		},
		resolveDevice: func(name string) (string, error) { return name, nil },
		counterSnapshot: func(transport.InstanceKey) (transport.CounterSnapshot, bool) {
			return transport.CounterSnapshot{}, false
		},
		resetCounters: func(transport.InstanceKey) {},
	}
}

func (p *conformanceVRRPPlatform) snapshotDevices() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Sorted(maps.Keys(p.devices))
}

func (p *conformanceVRRPPlatform) snapshotOpenKeys() []transport.InstanceKey {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]transport.InstanceKey, 0, len(p.live))
	for k := range p.live {
		out = append(out, k)
	}
	slices.SortFunc(out, func(a, b transport.InstanceKey) int {
		if c := cmp.Compare(a.Interface, b.Interface); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Family, b.Family); c != 0 {
			return c
		}
		return cmp.Compare(a.VRID, b.VRID)
	})
	return out
}

func conformanceVRRPDeps() engineDeps {
	return engineDeps{
		sendAdvert:         func(transport.InstanceKey, uint8, int) error { return nil },
		updateAdvert:       func(transport.InstanceKey, transport.AdvertParams) error { return nil },
		announceMaster:     func(transport.InstanceKey, []netip.Addr) {},
		installVIPs:        func(string, string, []string) error { return nil },
		removeVIPs:         func(string) {},
		recordRxError:      func(transport.InstanceKey, string) {},
		emitState:          func(GroupSpec, fsm.State, fsm.State, string) {},
		setAcceptFilter:    func(string, []netip.Addr, bool) error { return nil },
		clearAcceptFilter:  func(string) error { return nil },
		setOwnerFilter:     func(string, string, []netip.Addr) error { return nil },
		clearOwnerFilter:   func(string) error { return nil },
		setBackupFilter:    func(string, string) error { return nil },
		clearBackupFilter:  func(string) error { return nil },
		joinSolicitedNode:  func(string, string, []netip.Addr) error { return nil },
		leaveSolicitedNode: func(string) error { return nil },
		parentReady:        func(string, string) bool { return true },
		linkUp:             func(string) (bool, error) { return true, nil },
		watchLinks:         func([]string) (<-chan struct{}, func()) { return make(chan struct{}), func() {} },
		refreshAddresses:   func(transport.InstanceKey) {},
		advertSource:       func(transport.InstanceKey) (netip.Addr, bool) { return netip.Addr{}, false },
	}
}

type conformanceInstanceView struct {
	Interface         string
	Unit              string
	Family            string
	Group             string
	VRID              uint8
	Device            string
	State             string
	Version           uint8
	Priority          uint8
	EffectivePriority uint8
	IntervalMs        int
	VIPs              []string
}

type conformanceObservedState struct {
	Instances []conformanceInstanceView
	Devices   []string
	OpenKeys  []transport.InstanceKey
}

type conformanceHarness struct {
	ctx        context.Context
	cancel     context.CancelFunc
	plat       *conformanceVRRPPlatform
	host       *backendHost
	pluginEnd  net.Conn
	engineEnd  net.Conn
	mux        *rpc.MuxConn
	serveDone  chan struct{}
	pluginDone chan struct{}
	seen       chan string
	started    bool
	closed     bool
}

type conformanceVRRPClock struct {
	clock.RealClock
	now time.Time
}

func (c conformanceVRRPClock) Now() time.Time { return c.now }

func (conformanceVRRPClock) NewTimer(time.Duration) clock.Timer {
	return conformanceVRRPTimer{c: make(chan time.Time)}
}

type conformanceVRRPTimer struct {
	c chan time.Time
}

func (conformanceVRRPTimer) Stop() bool               { return true }
func (conformanceVRRPTimer) Reset(time.Duration) bool { return true }
func (t conformanceVRRPTimer) C() <-chan time.Time    { return t.c }

func newConformanceHarness() (registry.ReloadConformanceHarness, error) {
	ctx, cancel := context.WithCancel(context.Background())
	plat := newConformanceVRRPPlatform()
	clk := conformanceVRRPClock{now: time.Date(2026, time.December, 22, 12, 0, 0, 0, time.UTC)}
	eng := newEngine(clk, plat.platform(), conformanceVRRPDeps())
	host := newBackendHost(eng, BackendDeps{Logger: logger}, false)

	pluginEnd, engineEnd := net.Pipe()
	h := &conformanceHarness{
		ctx:        ctx,
		cancel:     cancel,
		plat:       plat,
		host:       host,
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

	var (
		cfgMu          sync.Mutex
		pendingBackend string
		pendingSpecs   []GroupSpec
		havePending    bool
	)
	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		backend, specs, err := parseAndVerify(sdkConfigSections(sections))
		if err != nil {
			return err
		}
		cfgMu.Lock()
		pendingBackend, pendingSpecs, havePending = backend, specs, true
		cfgMu.Unlock()
		return nil
	})
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		backend, specs, err := parseAndVerify(sdkConfigSections(sections))
		if err != nil {
			return err
		}
		return h.host.apply(backend, specs)
	})
	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		cfgMu.Lock()
		backend, specs, ok := pendingBackend, pendingSpecs, havePending
		havePending = false
		cfgMu.Unlock()
		if !ok {
			return nil
		}
		return h.host.apply(backend, specs)
	})
	p.OnConfigRollback(func(_ string) error {
		cfgMu.Lock()
		pendingBackend, pendingSpecs, havePending = "", nil, false
		cfgMu.Unlock()
		return nil
	})
	p.OnExecuteCommand(func(_ string, command string, _ []string, _ string, pipe []sdk.PipeOperation) (string, any, error) {
		return handleCommand(h.host, command, pipe)
	})

	_ = p.Run(h.ctx, &sdk.Registration{ //nolint:errcheck // loop exits on transport shutdown
		WantsConfig:  []string{configRoot},
		VerifyBudget: 1,
		ApplyBudget:  1,
		Commands:     commandDecls(),
		Pipes:        pipeDecls(),
		Sends:        vrrpSends(),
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
			return fmt.Errorf("vrrp conformance waiting for %s: %w", method, ctx.Err())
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
	sections, err := config.BuildPluginConfigSections(tree, []string{configRoot, sysctlRoot})
	if err != nil {
		return fmt.Errorf("vrrp build sections: %w", err)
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
	for {
		views, err := h.observeViews(ctx)
		if err != nil {
			return nil, err
		}
		ready := true
		for _, v := range views {
			if v.Version == 0 {
				ready = false
				break
			}
		}
		if ready {
			return conformanceObservedState{
				Instances: views,
				Devices:   h.plat.snapshotDevices(),
				OpenKeys:  h.plat.snapshotOpenKeys(),
			}, nil
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("vrrp conformance waiting for instance startup: %w", ctx.Err())
		case <-time.After(2 * time.Millisecond):
		}
	}
}

func (h *conformanceHarness) observeViews(ctx context.Context) ([]conformanceInstanceView, error) {
	answer, err := h.mux.CallAnswer(ctx, conformanceCallbackExecCmd, rpc.ExecuteCommandInput{
		Serial:  "conformance",
		Command: cmdShowVRRP,
	})
	if err != nil {
		return nil, fmt.Errorf("vrrp show command: %w", err)
	}
	var doc json.RawMessage
	for record := range answer.Records {
		doc = record.Item
	}
	if err := answer.Err(); err != nil {
		return nil, fmt.Errorf("vrrp show answer: %w", err)
	}
	var envelope struct {
		Instances []InstanceView `json:"instances"`
	}
	if len(doc) > 0 {
		if err := json.Unmarshal(doc, &envelope); err != nil {
			return nil, fmt.Errorf("vrrp decode show views: %w", err)
		}
	}
	views := make([]conformanceInstanceView, 0, len(envelope.Instances))
	for i := range envelope.Instances {
		v := &envelope.Instances[i]
		vips := slices.Clone(v.VIPs)
		slices.Sort(vips)
		views = append(views, conformanceInstanceView{
			Interface:         v.Interface,
			Unit:              v.Unit,
			Family:            v.Family,
			Group:             v.Group,
			VRID:              v.VRID,
			Device:            v.Device,
			State:             v.State,
			Version:           v.Version,
			Priority:          v.Priority,
			EffectivePriority: v.EffectivePriority,
			IntervalMs:        v.ConfiguredIntervalMs,
			VIPs:              vips,
		})
	}
	slices.SortFunc(views, func(a, b conformanceInstanceView) int {
		if c := cmp.Compare(a.Interface, b.Interface); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Unit, b.Unit); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Family, b.Family); c != 0 {
			return c
		}
		return cmp.Compare(a.Group, b.Group)
	})

	return views, nil
}

func (h *conformanceHarness) Close() error {
	if h.closed {
		return nil
	}
	h.closed = true
	h.cancel()
	_ = h.mux.Close()       //nolint:errcheck // best-effort transport close
	_ = h.engineEnd.Close() //nolint:errcheck // best-effort pipe close
	_ = h.pluginEnd.Close() //nolint:errcheck // best-effort pipe close
	<-h.serveDone
	<-h.pluginDone
	h.host.stop()
	return nil
}
