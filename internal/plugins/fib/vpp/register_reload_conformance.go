// Design: docs/architecture/plugin/plugin-system.md -- reload conformance fixture

package fibvpp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/segmentrouting"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	conformanceFibVPPMethodCaps     = "ze-plugin-engine:declare-capabilities"
	conformanceFibVPPMethodReady    = "ze-plugin-engine:ready"
	conformanceFibVPPCBConfigure    = "ze-plugin-callback:configure"
	conformanceFibVPPCBShareReg     = "ze-plugin-callback:share-registry"
	conformanceFibVPPCBConfigVerify = "ze-plugin-callback:config-verify"
	conformanceFibVPPCBConfigApply  = "ze-plugin-callback:config-apply"
	conformanceFibVPPCBConfigCommit = "ze-plugin-callback:config-committed"
	conformanceFibVPPCBDoctorCheck  = "ze-plugin-callback:doctor-check"
	conformanceFibVPPCBBye          = "ze-plugin-callback:bye"
	conformanceFibVPPTxID           = "conformance-fib-vpp-tx"
	conformanceFibVPPTimeout        = 8 * time.Second
	conformanceFibVPPConnTries      = 20
	conformanceFibVPPConnStep       = 50 * time.Millisecond
	conformanceFibVPPSourceName     = "ze-fib-vpp"
	conformanceFibVPPLeafPrefix     = "prefix"
)

func init() {
	if err := registry.RegisterReloadConformance("fib-vpp", registry.ReloadConformanceFixture{
		Trees: conformanceFibVPPTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newFibVPPConformanceHarness()
		},
	}); err != nil {
		panic("BUG: fib-vpp: register reload conformance: " + err.Error())
	}
}

func conformanceFibVPPTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"fib": map[string]any{
			vppDataPlane: map[string]any{
				leafTableID:         "0",
				"batch-size":        "32",
				"batch-interval-ms": "15",
				leafSRv6: map[string]any{
					leafSRv6Locator: "loc-a",
				},
			},
		},
		"segment-routing": map[string]any{
			leafSRv6: map[string]any{
				leafSRv6Locator: map[string]any{
					"loc-a": map[string]any{
						conformanceFibVPPLeafPrefix: "2001:db8:1::/48",
					},
				},
			},
		},
	}
	treeB = map[string]any{
		"fib": map[string]any{
			vppDataPlane: map[string]any{
				leafTableID:         "0",
				"batch-size":        "128",
				"batch-interval-ms": "40",
				leafSRv6: map[string]any{
					leafSRv6Locator: "loc-b",
				},
			},
		},
		"segment-routing": map[string]any{
			leafSRv6: map[string]any{
				leafSRv6Locator: map[string]any{
					"loc-b": map[string]any{
						conformanceFibVPPLeafPrefix: "2001:db8:2::/48",
					},
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceFibVPPSub struct {
	id uint64
	ns string
	ev string
	fn func(any)
}

type conformanceFibVPPEventBus struct {
	mu   sync.Mutex
	next uint64
	subs []conformanceFibVPPSub
}

func (b *conformanceFibVPPEventBus) Emit(ns, ev string, data any) (int, error) {
	b.mu.Lock()
	var matched []func(any)
	for _, sub := range b.subs {
		if sub.ns != ns {
			continue
		}
		if sub.ev != ev {
			continue
		}
		matched = append(matched, sub.fn)
	}
	b.mu.Unlock()
	for _, fn := range matched {
		fn(data)
	}
	return len(matched), nil
}

func (b *conformanceFibVPPEventBus) Subscribe(ns, ev string, fn func(any)) func() {
	b.mu.Lock()
	b.next++
	id := b.next
	b.subs = append(b.subs, conformanceFibVPPSub{
		id: id,
		ns: ns,
		ev: ev,
		fn: fn,
	})
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		for i, sub := range b.subs {
			if sub.id == id {
				b.subs = slices.Delete(b.subs, i, i+1)
				break
			}
		}
		b.mu.Unlock()
	}
}

type fibVPPObservedLocator struct {
	Name   string
	Prefix string
}

type fibVPPObservedState struct {
	TableID         uint32
	BatchSize       uint16
	BatchIntervalMs uint16
	SRv6Selector    string
	SRv6Locators    []fibVPPObservedLocator
	ShowOK          bool
	DoctorOK        bool
	FIBSourceActive bool
}

type fibVPPConformanceHarness struct {
	emulator         vppcomp.ConformanceEmulator
	emulatorCancel   context.CancelFunc
	connector        *vppcomp.Connector
	restoreConnector func()
	engineEnd        net.Conn
	pluginEnd        net.Conn
	mux              *rpc.MuxConn
	bridge           *rpc.DirectBridge
	bus              *conformanceFibVPPEventBus
	prevBus          *ze.EventBus
	rtObserver       atomic.Pointer[fibVPPRuntimeObserver]
	engineDone       chan int
	prevTree         map[string]any
	started          bool
	closeOnce        sync.Once
	closeErr         error
}

var fibVPPConformanceHarnessMu sync.Mutex

func newFibVPPConformanceHarness() (*fibVPPConformanceHarness, error) {
	emuCtx, emuCancel := context.WithCancel(context.Background())
	emu, err := vppcomp.StartConformanceEmulator(emuCtx)
	if err != nil {
		emuCancel()
		return nil, err
	}
	if capErr := vppcomp.CheckConformanceProcessCapability(); capErr != nil {
		emuCancel()
		_ = emu.Close()
		return nil, fmt.Errorf("%w: %w", registry.ErrReloadConformancePrerequisite, capErr)
	}
	connectCtx, connectCancel := context.WithTimeout(context.Background(), conformanceFibVPPTimeout)
	defer connectCancel()
	conn := vppcomp.NewConnector(emu.SocketPath())
	if err := conn.Connect(connectCtx, conformanceFibVPPConnTries, conformanceFibVPPConnStep); err != nil {
		emuCancel()
		_ = emu.Close()
		return nil, fmt.Errorf("fib-vpp conformance connect: %w", err)
	}

	fibVPPConformanceHarnessMu.Lock()
	sdk.HostOwnsSignals()

	restoreConnector := vppcomp.SetActiveConnectorForConformance(conn)
	prevBus := eventBusPtr.Load()
	bus := &conformanceFibVPPEventBus{}
	setFibVPPEventBus(bus)

	engineEnd, pluginEnd := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(dispatchFibVPPConformanceRPC)
	bridgedConn := rpc.NewBridgedConn(pluginEnd, bridge)

	h := &fibVPPConformanceHarness{
		emulator:         emu,
		emulatorCancel:   emuCancel,
		connector:        conn,
		restoreConnector: restoreConnector,
		engineEnd:        engineEnd,
		pluginEnd:        pluginEnd,
		mux:              rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		bridge:           bridge,
		bus:              bus,
		prevBus:          prevBus,
		engineDone:       make(chan int, 1),
	}
	go h.runPlugin(bridgedConn)
	return h, nil
}

func dispatchFibVPPConformanceRPC(_ context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
	switch method {
	case rpc.MethodStateGet:
		return json.Marshal(rpc.StateOutput{Status: rpc.StateAbsent})
	case rpc.MethodStateList, rpc.MethodStatePut, rpc.MethodStateRemove:
		return json.Marshal(rpc.StateOutput{Status: rpc.StateOK})
	case rpc.MethodReportIssue, rpc.MethodMetricsPublish, rpc.MethodEmitEvent,
		rpc.MethodSubscribeEvents, rpc.MethodUnsubscribeEvents:
		return json.RawMessage("{}"), nil
	default:
		return nil, fmt.Errorf("fib-vpp conformance: unexpected engine RPC %q", method)
	}
}

func (h *fibVPPConformanceHarness) onRuntime(obs *fibVPPRuntimeObserver) {
	h.rtObserver.Store(obs)
}

func (h *fibVPPConformanceHarness) runPlugin(conn net.Conn) {
	h.engineDone <- runFibVPPWithOpenerAndObserver(conn, openFibVPPWriter, h.onRuntime)
}

func (h *fibVPPConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	if tree == nil {
		return errors.New("fib-vpp conformance: config tree is nil")
	}
	treeCopy := maps.Clone(tree)
	sections, err := config.BuildReloadSections(
		nil,
		h.prevTree,
		treeCopy,
		[]string{configRoot, segmentrouting.SRv6SectionPath},
		nil,
	)
	if err != nil {
		return err
	}
	if !h.started {
		if err := h.startup(ctx, sections); err != nil {
			return err
		}
		h.started = true
		h.prevTree = treeCopy
		return nil
	}
	return h.reload(ctx, sections, treeCopy)
}

func (h *fibVPPConformanceHarness) startup(ctx context.Context, sections []rpc.ConfigSection) error {
	if err := h.expectMethod(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      "fib-vpp",
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceFibVPPCBConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("configure: %w", err)
	}
	if err := h.expectOK(ctx, conformanceFibVPPMethodCaps); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceFibVPPCBShareReg, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("share-registry: %w", err)
	}
	if err := h.expectOK(ctx, conformanceFibVPPMethodReady); err != nil {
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

func (h *fibVPPConformanceHarness) reload(ctx context.Context, sections []rpc.ConfigSection, tree map[string]any) error {
	verifyRaw, err := json.Marshal(&rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return err
	}
	verifyResp, err := h.bridge.SendCallback(ctx, conformanceFibVPPCBConfigVerify, verifyRaw)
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

	diffSections := make([]rpc.ConfigDiffSection, 0, len(sections))
	for _, sec := range sections {
		diffSections = append(diffSections, rpc.ConfigDiffSection{Root: sec.Root})
	}
	applyRaw, err := json.Marshal(&rpc.ConfigApplyInput{Sections: diffSections})
	if err != nil {
		return err
	}
	applyResp, err := h.bridge.SendCallback(ctx, conformanceFibVPPCBConfigApply, applyRaw)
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

	commitRaw, err := json.Marshal(map[string]any{"transaction-id": conformanceFibVPPTxID})
	if err != nil {
		return err
	}
	if _, err := h.bridge.SendCallback(ctx, conformanceFibVPPCBConfigCommit, commitRaw); err != nil {
		return fmt.Errorf("config-committed: %w", err)
	}
	h.prevTree = tree
	return nil
}

func (h *fibVPPConformanceHarness) Observe(ctx context.Context) (any, error) {
	obs := h.rtObserver.Load()
	if obs == nil {
		return nil, errors.New("fib-vpp conformance: runtime observer is not initialized")
	}
	tableID, batch, loc := obs.snapshot()
	var selector string
	var locators []fibVPPObservedLocator
	if loc != nil {
		selector = loc.selector
		all := loc.locators.All()
		locators = make([]fibVPPObservedLocator, 0, len(all))
		for _, entry := range all {
			locators = append(locators, fibVPPObservedLocator{
				Name:   entry.Name(),
				Prefix: entry.Prefix().String(),
			})
		}
		slices.SortFunc(locators, func(a, b fibVPPObservedLocator) int {
			return strings.Compare(a.Name, b.Name)
		})
	}

	showOut, err := h.bridge.ExecuteCommand(ctx, "conformance-show", cmdShowVPP, nil, "", nil)
	if err != nil {
		return nil, fmt.Errorf("fib-vpp conformance: execute %q: %w", cmdShowVPP, err)
	}
	showOK := showOut.Status == "done"
	if !showOK {
		return nil, fmt.Errorf("fib-vpp conformance: %q status = %q (data=%s)", cmdShowVPP, showOut.Status, string(showOut.Data))
	}

	docRaw, err := json.Marshal(rpc.DoctorCheckInput{Name: tableIDCheckName})
	if err != nil {
		return nil, err
	}
	docResp, err := h.bridge.SendCallback(ctx, conformanceFibVPPCBDoctorCheck, docRaw)
	if err != nil {
		return nil, fmt.Errorf("fib-vpp conformance: doctor check %s: %w", tableIDCheckName, err)
	}
	var docOut rpc.DoctorCheckOutput
	if err := json.Unmarshal(docResp, &docOut); err != nil {
		return nil, fmt.Errorf("fib-vpp conformance: unmarshal doctor check: %w", err)
	}
	doctorOK := len(docOut.Diagnostics) == 0
	if !doctorOK {
		d := docOut.Diagnostics[0]
		return nil, fmt.Errorf("fib-vpp conformance: doctor check %s failed (%s: %s)", tableIDCheckName, d.Code, d.Message)
	}

	fibSourceActive := slices.Contains(h.emulator.FIBSources(), conformanceFibVPPSourceName)
	if !fibSourceActive {
		return nil, fmt.Errorf("fib-vpp conformance: emulator FIBSources=%v missing %q", h.emulator.FIBSources(), conformanceFibVPPSourceName)
	}
	if strictErr := h.emulator.StrictError(); strictErr != nil {
		return nil, fmt.Errorf("fib-vpp conformance: %w", strictErr)
	}

	return fibVPPObservedState{
		TableID:         tableID,
		BatchSize:       batch.size,
		BatchIntervalMs: batch.intervalMs,
		SRv6Selector:    selector,
		SRv6Locators:    locators,
		ShowOK:          showOK,
		DoctorOK:        doctorOK,
		FIBSourceActive: fibSourceActive,
	}, nil
}

func (h *fibVPPConformanceHarness) expectMethod(ctx context.Context, want string, result any) error {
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

func (h *fibVPPConformanceHarness) expectOK(ctx context.Context, want string) error {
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

func (h *fibVPPConformanceHarness) Close() error {
	h.closeOnce.Do(func() {
		defer fibVPPConformanceHarnessMu.Unlock()
		defer func() {
			if h.restoreConnector != nil {
				h.restoreConnector()
			}
			if h.prevBus != nil {
				setFibVPPEventBus(*h.prevBus)
			} else {
				eventBusPtr.Store(nil)
			}
			if h.connector != nil {
				h.connector.Close()
			}
			if h.emulatorCancel != nil {
				h.emulatorCancel()
			}
			if h.emulator != nil {
				h.closeErr = errors.Join(h.closeErr, h.emulator.Close())
			}
		}()
		if h.started && h.bridge.Ready() {
			ctx, cancel := context.WithTimeout(context.Background(), conformanceFibVPPTimeout)
			byeRaw, _ := json.Marshal(&rpc.ByeInput{Reason: "conformance-close"})
			_, _ = h.bridge.SendCallback(ctx, conformanceFibVPPCBBye, byeRaw) //nolint:errcheck // best-effort graceful shutdown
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
