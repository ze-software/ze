// Design: docs/architecture/plugin/plugin-system.md -- reload conformance fixture

package vpp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"path/filepath"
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
	conformanceVPPMethodCaps       = "ze-plugin-engine:declare-capabilities"
	conformanceVPPMethodReady      = "ze-plugin-engine:ready"
	conformanceVPPCBConfigure      = "ze-plugin-callback:configure"
	conformanceVPPCBShareReg       = "ze-plugin-callback:share-registry"
	conformanceVPPCBConfigVerify   = "ze-plugin-callback:config-verify"
	conformanceVPPCBConfigApply    = "ze-plugin-callback:config-apply"
	conformanceVPPCBConfigCommit   = "ze-plugin-callback:config-committed"
	conformanceVPPCBBye            = "ze-plugin-callback:bye"
	conformanceVPPTxID             = "conformance-vpp-tx"
	conformanceVPPTimeout          = 8 * time.Second
	conformanceVPPLeafLCP          = "lcp"
	conformanceVPPLeafNetns        = "netns"
	conformanceVPPLeafStats        = "stats"
	conformanceVPPLeafPollInterval = "poll-interval"
	conformanceVPPLeafGroups       = "groups"
)

// ConformanceEmulator is the minimal GoVPP binary-API emulator handle used by
// VPP and fib-vpp reload conformance harnesses without importing internal/test.
type ConformanceEmulator interface {
	SocketPath() string
	StrictError() error
	SockclntCreateCount() int
	FIBSources() []string
	IPTableIDs() []uint32
	Close() error
}

// ConformanceEmulatorStarter launches an isolated GoVPP emulator for one
// conformance harness run, optionally pre-seeding extra IP tables.
type ConformanceEmulatorStarter func(ctx context.Context, initialIPTables ...uint32) (ConformanceEmulator, error)

var (
	conformanceEmulatorMu      sync.Mutex
	conformanceEmulatorStarter ConformanceEmulatorStarter
)

// RegisterConformanceEmulatorStarter installs fn as the emulator factory for
// VPP reload conformance fixtures and returns a callback restoring the prior
// registration for t.Cleanup.
func RegisterConformanceEmulatorStarter(fn ConformanceEmulatorStarter) func() {
	conformanceEmulatorMu.Lock()
	prev := conformanceEmulatorStarter
	conformanceEmulatorStarter = fn
	conformanceEmulatorMu.Unlock()
	return func() {
		conformanceEmulatorMu.Lock()
		conformanceEmulatorStarter = prev
		conformanceEmulatorMu.Unlock()
	}
}

// StartConformanceEmulator launches an isolated conformance emulator through
// the registered starter, failing closed when none is registered.
func StartConformanceEmulator(ctx context.Context, initialIPTables ...uint32) (ConformanceEmulator, error) {
	conformanceEmulatorMu.Lock()
	fn := conformanceEmulatorStarter
	conformanceEmulatorMu.Unlock()
	if fn == nil {
		return nil, errors.New("vpp: no conformance emulator starter is registered")
	}
	return fn(ctx, initialIPTables...)
}

// SetActiveConnectorForConformance publishes c as the active VPP connector for
// conformance tests and returns a callback restoring connectorRef afterwards.
func SetActiveConnectorForConformance(c *Connector) func() {
	connectorMu.Lock()
	prev := connectorRef
	connectorRef = c
	connectorMu.Unlock()
	return func() {
		connectorMu.Lock()
		connectorRef = prev
		connectorMu.Unlock()
	}
}

// ConnectForConformance connects to the running VPP that settings name, whoever started it,
// for a test against a real VPP. A VPPManager leaves a VPP alone that ze did not start. It
// publishes the connector and the statistics reader as the manager does. A statistics socket
// that gives no reader is an error. The caller MUST call the returned function, which closes
// the reader and then the connection.
func ConnectForConformance(ctx context.Context, settings *VPPSettings) (*Connector, func(), error) {
	manager := NewVPPManagerCommand(settings, filepath.Dir(settings.APISocket), nil)
	conn := manager.connector
	if err := conn.Connect(ctx, 20, 500*time.Millisecond); err != nil {
		return nil, nil, fmt.Errorf("vpp conformance: %w", err)
	}
	restore := SetActiveConnectorForConformance(conn)
	generation, err := conn.ConnectionGeneration()
	if err != nil {
		restore()
		conn.Close()
		return nil, nil, fmt.Errorf("vpp conformance: connection to %s: %w", settings.APISocket, err)
	}
	stats, err := manager.connectRuntimeStatsGeneration(ctx, generation, func(path string) (runtimeStatsClient, error) {
		return connectStats(path, conn, generation)
	})
	if err != nil {
		restore()
		conn.Close()
		return nil, nil, fmt.Errorf("vpp conformance: statistics from %s: %w", settings.Stats.SocketPath, err)
	}
	return conn, func() {
		stats.Close()
		restore()
		conn.Close()
	}, nil
}

// CheckConformanceProcessCapability reports whether the current host supports
// VPP's physical peer identity checks (Linux SO_PEERPIDFD and pidfs).
func CheckConformanceProcessCapability() error {
	return probePhysicalProcessCapability()
}

func init() {
	if err := registry.RegisterReloadConformance(componentVPP, registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newVPPConformanceHarness()
		},
	}); err != nil {
		panic("BUG: " + componentVPP + ": register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		componentVPP: map[string]any{
			showFieldEnabled: yangTrue,
			conformanceVPPLeafLCP: map[string]any{
				conformanceVPPLeafNetns: "ze-conf-a",
			},
			conformanceVPPLeafStats: map[string]any{
				conformanceVPPLeafPollInterval: "15",
				conformanceVPPLeafGroups:       []any{StatGroupInterfaces, StatGroupErrors},
			},
		},
	}
	treeB = map[string]any{
		componentVPP: map[string]any{
			showFieldEnabled: yangTrue,
			conformanceVPPLeafLCP: map[string]any{
				conformanceVPPLeafNetns: "ze-conf-b",
			},
			conformanceVPPLeafStats: map[string]any{
				conformanceVPPLeafPollInterval: "45",
				conformanceVPPLeafGroups:       []any{StatGroupInterfaces, StatGroupNodes, StatGroupSystem},
			},
		},
	}
	return treeA, treeB
}

type conformanceVPPEventBus struct{}

func (conformanceVPPEventBus) Emit(string, string, any) (int, error)      { return 0, nil }
func (conformanceVPPEventBus) Subscribe(string, string, func(any)) func() { return func() {} }

type vppObservedState struct {
	Enabled           bool
	StartMethod       StartMethod
	Connected         bool
	LCPEnabled        bool
	LCPSync           bool
	LCPAutoSubint     bool
	LCPNetns          string
	StatsPollInterval uint16
	StatsGroups       []string
}

type vppConformanceHarness struct {
	emulator       ConformanceEmulator
	emulatorCancel context.CancelFunc
	engineEnd      net.Conn
	pluginEnd      net.Conn
	mux            *rpc.MuxConn
	bridge         *rpc.DirectBridge
	engineDone     chan int
	prevTree       map[string]any
	prevBus        ze.EventBus
	started        bool
	closeOnce      sync.Once
	closeErr       error
}

var vppConformanceHarnessMu sync.Mutex

func newVPPConformanceHarness() (*vppConformanceHarness, error) {
	emuCtx, emuCancel := context.WithCancel(context.Background())
	emu, err := StartConformanceEmulator(emuCtx)
	if err != nil {
		emuCancel()
		return nil, err
	}
	if capErr := probePhysicalProcessCapability(); capErr != nil {
		emuCancel()
		_ = emu.Close()
		return nil, fmt.Errorf("%w: %w", registry.ErrReloadConformancePrerequisite, capErr)
	}

	vppConformanceHarnessMu.Lock()
	sdk.HostOwnsSignals()

	eventBusMu.Lock()
	prevBus := eventBusRef
	eventBusRef = conformanceVPPEventBus{}
	eventBusMu.Unlock()

	engineEnd, pluginEnd := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(_ context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
		switch method {
		case rpc.MethodStateGet:
			return json.Marshal(rpc.StateOutput{Status: rpc.StateAbsent})
		case rpc.MethodStatePut, rpc.MethodStateRemove:
			return json.Marshal(rpc.StateOutput{Status: rpc.StateOK})
		case rpc.MethodReportIssue, rpc.MethodMetricsPublish, rpc.MethodEmitEvent,
			rpc.MethodSubscribeEvents, rpc.MethodUnsubscribeEvents:
			return json.RawMessage("{}"), nil
		default:
			return nil, fmt.Errorf("vpp conformance: unexpected engine RPC %q", method)
		}
	})
	bridgedConn := rpc.NewBridgedConn(pluginEnd, bridge)

	h := &vppConformanceHarness{
		emulator:       emu,
		emulatorCancel: emuCancel,
		engineEnd:      engineEnd,
		pluginEnd:      pluginEnd,
		mux:            rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		bridge:         bridge,
		engineDone:     make(chan int, 1),
		prevBus:        prevBus,
	}
	go h.runPlugin(bridgedConn)
	return h, nil
}

func (h *vppConformanceHarness) runPlugin(conn net.Conn) {
	h.engineDone <- runVPPEngineWithOptions(conn, runVPPConformanceManager, false)
}

func runVPPConformanceManager(ctx context.Context, settings *VPPSettings, requirements *startupRequirements,
	reconnected bool, receipt chan<- startupSignal) (failure error) {
	manager := NewVPPManagerCommand(settings, filepath.Dir(settings.APISocket), nil)
	manager.requirements = requirements
	manager.hasRunOnce = reconnected
	manager.startup = receipt
	defer func() { manager.notifyStartup(failure) }()

	setActiveConnector(manager.connector)
	defer setActiveConnector(nil)
	setActiveVPPStartMethod(StartMethodExec)
	defer setActiveVPPStartMethod(StartMethodNone)
	setActiveLCPSettings(settings.LCP, true)
	defer setActiveLCPSettings(LCPSettings{}, false)

	connectCtx, connectCancel := context.WithTimeout(ctx, conformanceVPPTimeout)
	defer connectCancel()
	if err := manager.connector.Connect(connectCtx, 10, 50*time.Millisecond); err != nil {
		return err
	}
	defer manager.connector.Close()

	stats, err := manager.activateRuntimeStats(ctx, func(path string) (runtimeStatsClient, error) {
		gen, genErr := manager.connector.ConnectionGeneration()
		if genErr != nil {
			return nil, genErr
		}
		return connectStats(path, manager.connector, gen)
	})
	if err != nil {
		return err
	}
	if stats != nil {
		defer stats.Close()
	}
	defer manager.retireReadiness()

	loss, err := manager.connector.ConnectionLoss()
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return nil
	case err := <-loss:
		return err
	}
}

func cloneVPPConformanceTree(tree map[string]any, socketPath string) (map[string]any, error) {
	if tree == nil {
		return nil, errors.New("vpp conformance: config tree is nil")
	}
	rawVPP, ok := tree[componentVPP].(map[string]any)
	if !ok {
		return nil, errors.New("vpp conformance: missing 'vpp' container")
	}
	vppCopy := maps.Clone(rawVPP)
	vppCopy["api-socket"] = socketPath
	statsCopy := make(map[string]any)
	if existingStats, ok := vppCopy[conformanceVPPLeafStats].(map[string]any); ok {
		maps.Copy(statsCopy, existingStats)
	}
	// Isolate statseg from any host /run/vpp/stats.sock on Linux test machines.
	statsCopy["socket-path"] = filepath.Join(filepath.Dir(socketPath), "no-stats.sock")
	vppCopy[conformanceVPPLeafStats] = statsCopy

	treeCopy := maps.Clone(tree)
	treeCopy[componentVPP] = vppCopy
	return treeCopy, nil
}

func (h *vppConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	effectiveTree, err := cloneVPPConformanceTree(tree, h.emulator.SocketPath())
	if err != nil {
		return err
	}
	sections, err := config.BuildReloadSections(nil, h.prevTree, effectiveTree, []string{componentVPP}, nil)
	if err != nil {
		return err
	}
	if !h.started {
		if err := h.startup(ctx, sections); err != nil {
			return err
		}
		h.started = true
		h.prevTree = effectiveTree
		return nil
	}
	return h.reload(ctx, sections, effectiveTree)
}

func (h *vppConformanceHarness) startup(ctx context.Context, sections []rpc.ConfigSection) error {
	if err := h.expectMethod(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      componentVPP,
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceVPPCBConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("configure: %w", err)
	}
	if err := h.expectOK(ctx, conformanceVPPMethodCaps); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceVPPCBShareReg, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("share-registry: %w", err)
	}
	if err := h.expectOK(ctx, conformanceVPPMethodReady); err != nil {
		return err
	}
	for !h.bridge.Ready() {
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait bridge ready: %w", ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	if _, err := h.bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("runtime-ready: %w", err)
	}
	return nil
}

func (h *vppConformanceHarness) reload(ctx context.Context, sections []rpc.ConfigSection, tree map[string]any) error {
	verifyRaw, err := json.Marshal(&rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return err
	}
	verifyResp, err := h.bridge.SendCallback(ctx, conformanceVPPCBConfigVerify, verifyRaw)
	if err != nil {
		return fmt.Errorf("config-verify: %w", err)
	}
	var verifyOut rpc.ConfigVerifyOutput
	if err := json.Unmarshal(verifyResp, &verifyOut); err != nil {
		return fmt.Errorf("config-verify unmarshal: %w", err)
	}
	if verifyOut.Status == rpc.StatusError {
		return fmt.Errorf("config-verify refused: %s", verifyOut.Error)
	}

	applyRaw, err := json.Marshal(&rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: componentVPP}},
	})
	if err != nil {
		return err
	}
	applyResp, err := h.bridge.SendCallback(ctx, conformanceVPPCBConfigApply, applyRaw)
	if err != nil {
		return fmt.Errorf("config-apply: %w", err)
	}
	var applyOut rpc.ConfigApplyOutput
	if err := json.Unmarshal(applyResp, &applyOut); err != nil {
		return fmt.Errorf("config-apply unmarshal: %w", err)
	}
	if applyOut.Status == rpc.StatusError {
		return fmt.Errorf("config-apply refused: %s", applyOut.Error)
	}

	commitRaw, err := json.Marshal(map[string]any{"transaction-id": conformanceVPPTxID})
	if err != nil {
		return err
	}
	if _, err := h.bridge.SendCallback(ctx, conformanceVPPCBConfigCommit, commitRaw); err != nil {
		return fmt.Errorf("config-committed: %w", err)
	}
	h.prevTree = tree
	return nil
}

func (h *vppConformanceHarness) Observe(context.Context) (any, error) {
	settings, ok := getActiveVPPSettings()
	if !ok {
		return nil, errors.New("vpp conformance: active VPP settings are not published")
	}
	if settings == nil {
		return nil, errors.New("vpp conformance: active VPP settings are nil")
	}
	conn := GetActiveConnector()
	connected := conn != nil && conn.IsConnected()
	if !connected {
		return nil, errors.New("vpp conformance: active VPP connector is not connected")
	}
	method, methodActive := GetActiveVPPStartMethod()
	if !methodActive {
		return nil, errors.New("vpp conformance: active start method is not published")
	}
	if method != StartMethodExec {
		return nil, fmt.Errorf("vpp conformance: expected active start method %q, got %q", StartMethodExec, method)
	}
	lcp, lcpActive := GetActiveLCPSettings()
	if !lcpActive {
		return nil, errors.New("vpp conformance: active LCP settings are not published")
	}
	if h.emulator.SockclntCreateCount() < 1 {
		return nil, fmt.Errorf("vpp conformance: expected sockclnt_create >= 1, got %d", h.emulator.SockclntCreateCount())
	}
	if strictErr := h.emulator.StrictError(); strictErr != nil {
		return nil, fmt.Errorf("vpp conformance: %w", strictErr)
	}
	groups := slices.Clone(settings.Stats.EffectiveGroups())
	slices.Sort(groups)
	return vppObservedState{
		Enabled:           settings.Enabled,
		StartMethod:       method,
		Connected:         connected,
		LCPEnabled:        lcp.Enabled,
		LCPSync:           lcp.Sync,
		LCPAutoSubint:     lcp.AutoSubint,
		LCPNetns:          lcp.Netns,
		StatsPollInterval: settings.Stats.PollInterval,
		StatsGroups:       groups,
	}, nil
}

func (h *vppConformanceHarness) expectMethod(ctx context.Context, want string, result any) error {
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

func (h *vppConformanceHarness) expectOK(ctx context.Context, want string) error {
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

func (h *vppConformanceHarness) Close() error {
	h.closeOnce.Do(func() {
		defer vppConformanceHarnessMu.Unlock()
		defer func() {
			eventBusMu.Lock()
			eventBusRef = h.prevBus
			eventBusMu.Unlock()
			if h.emulatorCancel != nil {
				h.emulatorCancel()
			}
			if h.emulator != nil {
				h.closeErr = errors.Join(h.closeErr, h.emulator.Close())
			}
		}()
		if h.started && h.bridge.Ready() {
			ctx, cancel := context.WithTimeout(context.Background(), conformanceVPPTimeout)
			byeRaw, _ := json.Marshal(&rpc.ByeInput{Reason: "conformance-close"})
			_, _ = h.bridge.SendCallback(ctx, conformanceVPPCBBye, byeRaw) //nolint:errcheck // best-effort graceful shutdown
			cancel()
		}
		h.bridge.CloseCallbacks()
		_ = h.mux.Close()
		if err := h.engineEnd.Close(); err != nil && !errors.Is(err, io.ErrClosedPipe) && !errors.Is(err, net.ErrClosed) {
			h.closeErr = errors.Join(h.closeErr, err)
		}
		<-h.engineDone
	})
	return h.closeErr
}
