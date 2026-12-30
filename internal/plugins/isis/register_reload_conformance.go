// Design: docs/architecture/isis/isis-4-component-config.md -- IS-IS reload conformance fixture
// Related: register.go -- IS-IS plugin registration and SDK lifecycle
// Related: server.go -- IS-IS engine and fake transport backend seam

package isis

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

	"github.com/ze-software/ze/internal/component/config"
	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	isisredistribute "github.com/ze-software/ze/internal/plugins/isis/redistribute"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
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
	if err := registry.RegisterReloadConformance(componentName, registry.ReloadConformanceFixture{
		Trees:      conformanceTrees,
		NewHarness: newConformanceHarness,
	}); err != nil {
		panic("BUG: isis: reload conformance registration failed: " + err.Error())
	}
}

const (
	isisDefaultNETExample = "49.0001.0000.0000.0001.00"
	isisKeyInterfaces     = "interfaces"
	isisKeyCircuitType    = "circuit-type"
	isisKeyHelloInterval  = "hello-interval"
	isisKeyMetric         = "metric"
)

func conformanceTrees() (map[string]any, map[string]any) {
	treeA := map[string]any{
		configRoot: map[string]any{
			"net":   isisDefaultNETExample,
			"level": "l2",
			isisKeyInterfaces: map[string]any{
				labelInterface: map[string]any{
					"eth0": map[string]any{
						isisKeyCircuitType:   circuitTypeP2P,
						isisKeyHelloInterval: "3600",
						isisKeyMetric:        "10",
					},
				},
			},
		},
	}
	treeB := map[string]any{
		configRoot: map[string]any{
			"net":   isisDefaultNETExample,
			"level": "l1-l2",
			isisKeyInterfaces: map[string]any{
				labelInterface: map[string]any{
					"eth0": map[string]any{
						isisKeyCircuitType:   circuitTypeP2P,
						isisKeyHelloInterval: "3600",
						isisKeyMetric:        "25",
					},
					"eth1": map[string]any{
						isisKeyCircuitType:   circuitTypeP2P,
						isisKeyHelloInterval: "1800",
						isisKeyMetric:        "30",
					},
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceISISBackend struct {
	mu       sync.Mutex
	circuits map[string]*conformanceISISCircuit
}

func (b *conformanceISISBackend) OpenCircuit(name string) (transport.CircuitHandle, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.circuits == nil {
		b.circuits = make(map[string]*conformanceISISCircuit)
	}
	c := &conformanceISISCircuit{
		name:    name,
		backend: b,
		recv:    make(chan transport.RawFrame),
	}
	b.circuits[name] = c
	return c, nil
}

func (b *conformanceISISBackend) openNames() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Sorted(maps.Keys(b.circuits))
}

type conformanceISISCircuit struct {
	name    string
	backend *conformanceISISBackend
	recv    chan transport.RawFrame
	once    sync.Once
}

func (c *conformanceISISCircuit) IfIndex() int                                     { return 1 }
func (c *conformanceISISCircuit) HWAddr() [transport.MACLen]byte                   { return [transport.MACLen]byte{} }
func (c *conformanceISISCircuit) MTU() int                                         { return 1500 }
func (c *conformanceISISCircuit) Send(_, _ [transport.MACLen]byte, _ []byte) error { return nil }
func (c *conformanceISISCircuit) Recv() <-chan transport.RawFrame                  { return c.recv }
func (c *conformanceISISCircuit) Close() error {
	c.once.Do(func() {
		c.backend.mu.Lock()
		delete(c.backend.circuits, c.name)
		c.backend.mu.Unlock()
		close(c.recv)
	})
	return nil
}

type conformanceInterfaceState struct {
	Name          string
	Level         string
	CircuitType   string
	Metric        uint32
	HelloInterval uint16
	HoldMulti     uint8
	Passive       bool
}

type conformanceObservedState struct {
	Level        string
	OpenCircuits []string
	Interfaces   []conformanceInterfaceState
}

type conformanceHarness struct {
	ctx          context.Context
	cancel       context.CancelFunc
	tables       *locrib.TableSet
	backend      *conformanceISISBackend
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
	ctx, cancel := context.WithCancel(context.Background())
	prevConsumer, hadConsumer := configredist.LookupConsumer(ni.DefaultTableID, isisredistribute.ConsumerName)
	pluginEnd, engineEnd := net.Pipe()
	h := &conformanceHarness{
		ctx:          ctx,
		cancel:       cancel,
		tables:       locrib.NewTableSet(),
		backend:      &conformanceISISBackend{},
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
	p := sdk.NewWithConn(componentName, h.pluginEnd)
	runISISPluginWithOptions(h.ctx, p, isisRuntimeOptions{
		buildEngine: func(instance string, table uint32) (*engine, error) {
			return newEngineForTableSet(transport.New(h.backend), instance, table, h.tables)
		},
		links: func() (map[string]int, error) { return map[string]int{}, nil },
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
			return fmt.Errorf("isis conformance waiting for %s: %w", method, ctx.Err())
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
	sections, err := config.BuildPluginConfigSections(tree, []string{configRoot, instanceRoot, policy.RootName})
	if err != nil {
		return fmt.Errorf("isis build sections: %w", err)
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
		return fmt.Errorf("isis %s: %w", cmd, err)
	}
	var doc json.RawMessage
	for record := range answer.Records {
		doc = record.Item
	}
	if err := answer.Err(); err != nil {
		return fmt.Errorf("isis %s answer: %w", cmd, err)
	}
	if err := json.Unmarshal(doc, out); err != nil {
		return fmt.Errorf("isis %s decode: %w", cmd, err)
	}
	return nil
}

func (h *conformanceHarness) Observe(ctx context.Context) (any, error) {
	var overview struct {
		Level string `json:"level"`
	}
	if err := h.queryCommand(ctx, cmdShowISIS, &overview); err != nil {
		return nil, err
	}
	var ifaceEnv struct {
		Interfaces []interfaceRow `json:"interfaces"`
	}
	if err := h.queryCommand(ctx, cmdShowInterface, &ifaceEnv); err != nil {
		return nil, err
	}
	ifaces := make([]conformanceInterfaceState, 0, len(ifaceEnv.Interfaces))
	for _, row := range ifaceEnv.Interfaces {
		ifaces = append(ifaces, conformanceInterfaceState{
			Name:          row.Name,
			Level:         row.Level,
			CircuitType:   row.CircuitType,
			Metric:        row.Metric,
			HelloInterval: row.HelloInterval,
			HoldMulti:     row.HoldMulti,
			Passive:       row.Passive,
		})
	}
	slices.SortFunc(ifaces, func(a, b conformanceInterfaceState) int {
		return cmp.Compare(a.Name, b.Name)
	})

	return conformanceObservedState{
		Level:        overview.Level,
		OpenCircuits: h.backend.openNames(),
		Interfaces:   ifaces,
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
	if h.hadConsumer {
		configredist.ReregisterConsumer(ni.DefaultTableID, h.prevConsumer)
	}
	return nil
}
