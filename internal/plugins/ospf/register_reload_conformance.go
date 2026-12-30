// Design: docs/architecture/ospf/ospf-4-component-config.md -- OSPF reload conformance fixture
// Related: register.go -- OSPF plugin registration and lifecycle
// Related: vrf_runtime.go -- multi-VRF OSPF engine container

package ospf

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"

	bfdapi "github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/config"
	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	ifcomp "github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	ospfiface "github.com/ze-software/ze/internal/plugins/ospf/iface"
	ospfredistribute "github.com/ze-software/ze/internal/plugins/ospf/redistribute"
	"github.com/ze-software/ze/pkg/plugin/rpc"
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
	if err := registry.RegisterReloadConformance(Namespace, registry.ReloadConformanceFixture{
		Trees:      conformanceTrees,
		NewHarness: newConformanceHarness,
	}); err != nil {
		panic("BUG: ospf: reload conformance registration failed: " + err.Error())
	}
}

const (
	ospfBoolTrue   = "true"
	ospfKeyAreaID  = "area-id"
	ospfKeyCost    = "cost"
	ospfKeyAreas   = "areas"
	ospfKeyPassive = "passive"
)

func conformanceTrees() (map[string]any, map[string]any) {
	// Passive interfaces keep OSPF off raw IP sockets on both darwin and linux
	// while exercising full config verify/apply/rollback and child-instance
	// lifecycle inside runOSPFEngineWithOptions.
	treeA := map[string]any{
		Namespace: map[string]any{
			"router-id": "10.0.0.1",
			ospfKeyAreas: map[string]any{
				labelArea: map[string]any{
					"0": map[string]any{ospfKeyAreaID: "0"},
				},
			},
			keyInterfaces: map[string]any{
				labelInterface: map[string]any{
					"eth0": map[string]any{
						colArea:        "0",
						ospfKeyPassive: ospfBoolTrue,
						ospfKeyCost:    "17",
					},
				},
			},
		},
	}
	treeB := map[string]any{
		Namespace: map[string]any{
			"router-id": "10.0.0.1",
			ospfKeyAreas: map[string]any{
				labelArea: map[string]any{
					"0": map[string]any{ospfKeyAreaID: "0"},
				},
			},
			keyInterfaces: map[string]any{
				labelInterface: map[string]any{
					"eth0": map[string]any{
						colArea:        "0",
						ospfKeyPassive: ospfBoolTrue,
						ospfKeyCost:    "29",
					},
					"eth1": map[string]any{
						colArea:        "0",
						ospfKeyPassive: ospfBoolTrue,
						ospfKeyCost:    "42",
						"instance-id":  "5",
					},
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceInstanceSummary struct {
	InstanceID     uint8
	RouterID       string
	AreaCount      int
	InterfaceCount int
}

type conformanceInterfaceSummary struct {
	Name          string
	Area          string
	Cost          uint16
	Passive       bool
	NetworkType   string
	HelloInterval uint16
	DeadInterval  uint16
}

type conformanceObservedState struct {
	Instances  []conformanceInstanceSummary
	Interfaces []conformanceInterfaceSummary
}

type conformanceHarness struct {
	ctx          context.Context
	cancel       context.CancelFunc
	prevConsumer configredist.RedistConsumer
	hadConsumer  bool
	pluginEnd    net.Conn
	engineEnd    net.Conn
	mux          *rpc.MuxConn
	serveDone    chan struct{}
	pluginDone   chan struct{}
	seen         chan string
	started      bool
	closed       bool
}

func newConformanceHarness() (registry.ReloadConformanceHarness, error) {
	srWire.clear()
	ctx, cancel := context.WithCancel(context.Background())
	prevConsumer, hadConsumer := configredist.LookupConsumer(ni.DefaultTableID, ospfredistribute.ConsumerName)
	pluginEnd, engineEnd := net.Pipe()
	h := &conformanceHarness{
		ctx:          ctx,
		cancel:       cancel,
		prevConsumer: prevConsumer,
		hadConsumer:  hadConsumer,
		pluginEnd:    pluginEnd,
		engineEnd:    engineEnd,
		mux:          rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		serveDone:    make(chan struct{}),
		pluginDone:   make(chan struct{}),
		seen:         make(chan string, 32),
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
	runOSPFEngineWithOptions(h.pluginEnd, ospfRuntimeOptions{
		vrfLinks: func() (map[string]int, error) { return map[string]int{}, nil },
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
			return fmt.Errorf("ospf conformance waiting for %s: %w", method, ctx.Err())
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
	sections, err := config.BuildPluginConfigSections(tree, []string{Namespace, instanceRoot, bfdapi.ConfigRoot, ifcomp.ConfigRoot, policy.RootName})
	if err != nil {
		return fmt.Errorf("ospf build sections: %w", err)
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
		if err := h.callRPC(ctx, rpc.MethodRoutingActivate, struct{}{}); err != nil {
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

func (h *conformanceHarness) queryCommand(ctx context.Context, cmd string, out any) error {
	answer, err := h.mux.CallAnswer(ctx, conformanceCallbackExecCmd, rpc.ExecuteCommandInput{
		Serial:  "conformance",
		Command: cmd,
	})
	if err != nil {
		return fmt.Errorf("ospf %s: %w", cmd, err)
	}
	var doc json.RawMessage
	for record := range answer.Records {
		doc = record.Item
	}
	if err := answer.Err(); err != nil {
		return fmt.Errorf("ospf %s answer: %w", cmd, err)
	}
	if err := json.Unmarshal(doc, out); err != nil {
		return fmt.Errorf("ospf %s decode: %w", cmd, err)
	}
	return nil
}

func (h *conformanceHarness) Observe(ctx context.Context) (any, error) {
	var instEnv struct {
		Instances []instanceSummaryView `json:"instances"`
	}
	if err := h.queryCommand(ctx, cmdShowInstance, &instEnv); err != nil {
		return nil, err
	}
	instances := make([]conformanceInstanceSummary, 0, len(instEnv.Instances))
	for _, row := range instEnv.Instances {
		instances = append(instances, conformanceInstanceSummary{
			InstanceID:     row.InstanceID,
			RouterID:       row.RouterID,
			AreaCount:      row.AreaCount,
			InterfaceCount: row.InterfaceCount,
		})
	}
	slices.SortFunc(instances, func(a, b conformanceInstanceSummary) int {
		return cmp.Compare(a.InstanceID, b.InstanceID)
	})

	var ifaceEnv struct {
		Interfaces []ospfiface.Snapshot `json:"interfaces"`
	}
	if err := h.queryCommand(ctx, cmdShowInterface, &ifaceEnv); err != nil {
		return nil, err
	}
	ifaces := make([]conformanceInterfaceSummary, 0, len(ifaceEnv.Interfaces))
	for _, row := range ifaceEnv.Interfaces {
		ifaces = append(ifaces, conformanceInterfaceSummary{
			Name:          row.Name,
			Area:          row.Area,
			Cost:          row.Cost,
			Passive:       row.Passive,
			NetworkType:   row.NetworkType,
			HelloInterval: row.HelloInterval,
			DeadInterval:  row.DeadInterval,
		})
	}
	slices.SortFunc(ifaces, func(a, b conformanceInterfaceSummary) int {
		if c := cmp.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return cmp.Compare(a.Area, b.Area)
	})

	return conformanceObservedState{
		Instances:  instances,
		Interfaces: ifaces,
	}, nil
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
	srWire.clear()
	if h.hadConsumer {
		configredist.ReregisterConsumer(ni.DefaultTableID, h.prevConsumer)
	}
	return nil
}
