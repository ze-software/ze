// Design: docs/architecture/plugin/plugin-system.md -- reload conformance fixture

package connected

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/family"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	connectedevents "github.com/ze-software/ze/internal/plugins/connected/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	conformanceConnMethodCaps     = "ze-plugin-engine:declare-capabilities"
	conformanceConnMethodReady    = "ze-plugin-engine:ready"
	conformanceConnCBConfigure    = "ze-plugin-callback:configure"
	conformanceConnCBShareReg     = "ze-plugin-callback:share-registry"
	conformanceConnCBConfigVerify = "ze-plugin-callback:config-verify"
	conformanceConnCBConfigApply  = "ze-plugin-callback:config-apply"
	conformanceConnCBConfigCommit = "ze-plugin-callback:config-committed"
	conformanceConnCBBye          = "ze-plugin-callback:bye"
	conformanceConnTxID           = "conformance-connected-tx"
	conformanceConnTimeout        = 5 * time.Second
)

func init() {
	if err := registry.RegisterReloadConformance(pluginName, registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newConformanceHarness(), nil
		},
	}); err != nil {
		panic("BUG: " + pluginName + ": register reload conformance: " + err.Error())
	}
}

const keyImport = "import"

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		pluginName: map[string]any{
			"filter": map[string]any{
				keyImport: map[string]any{
					"final": "accept",
				},
			},
		},
	}
	treeB = map[string]any{
		pluginName: map[string]any{
			"filter": map[string]any{
				keyImport: map[string]any{
					"final": "deny",
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceObservedState struct {
	FinalDecision string
	VerdictAction ribpolicy.Action
	RouteInLocRIB bool
}

type conformanceHarness struct {
	ctx        context.Context
	cancel     context.CancelFunc
	tables     *locrib.TableSet
	rib        *locrib.RIB
	engineEnd  net.Conn
	pluginEnd  net.Conn
	mux        *rpc.MuxConn
	bridge     *rpc.DirectBridge
	engineDone chan int
	prevTree   map[string]any
	lastTree   map[string]any
	started    bool
	closeOnce  sync.Once
	closeErr   error
}

func newConformanceHarness() *conformanceHarness {
	sdk.HostOwnsSignals()
	ctx, cancel := context.WithCancel(context.Background())
	tables := locrib.NewTableSet()
	rib := tables.Main()

	engineEnd, pluginEnd := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(_ context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
		switch method {
		case rpc.MethodReportIssue, rpc.MethodMetricsPublish, rpc.MethodEmitEvent,
			rpc.MethodSubscribeEvents, rpc.MethodUnsubscribeEvents:
			return json.RawMessage("{}"), nil
		default:
			return nil, fmt.Errorf("connected conformance: unexpected engine RPC %q", method)
		}
	})
	bridgedConn := rpc.NewBridgedConn(pluginEnd, bridge)

	h := &conformanceHarness{
		ctx:        ctx,
		cancel:     cancel,
		tables:     tables,
		rib:        rib,
		engineEnd:  engineEnd,
		pluginEnd:  pluginEnd,
		mux:        rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		bridge:     bridge,
		engineDone: make(chan int, 1),
	}
	go h.runPlugin(bridgedConn)
	return h
}

func (h *conformanceHarness) runPlugin(conn net.Conn) {
	h.engineDone <- runConnectedPluginWithStores(h.ctx, conn, func() *locrib.RIB { return h.rib }, func() *locrib.TableSet { return h.tables })
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildReloadSections(nil, h.prevTree, tree, []string{pluginName}, nil)
	if err != nil {
		return err
	}
	if h.started {
		if err := h.reload(ctx, sections); err != nil {
			return err
		}
	} else {
		if err := h.startup(ctx, sections); err != nil {
			return err
		}
		payloadRaw, err := json.Marshal(ifaceevents.AddrPayload{
			Name:         "eth0",
			Unit:         0,
			Index:        1,
			Address:      "192.0.2.1",
			PrefixLength: 24,
			Family:       "ipv4",
		})
		if err != nil {
			return err
		}
		envelope, err := json.Marshal(rpc.EventEnvelope{
			Namespace: ifaceevents.Namespace,
			Event:     ifaceevents.EventAddrAdded,
			Payload:   payloadRaw,
		})
		if err != nil {
			return err
		}
		if err := h.bridge.DeliverEvents([]string{string(envelope)}); err != nil {
			return fmt.Errorf("deliver connected addr event: %w", err)
		}
		prefix := netip.MustParsePrefix("192.0.2.0/24")
		for {
			if _, ok := h.rib.Lookup(family.IPv4Unicast, prefix); ok {
				break
			}
			select {
			case <-ctx.Done():
				return fmt.Errorf("connected conformance: waiting for connected route in locrib: %w", ctx.Err())
			case <-time.After(time.Millisecond):
			}
		}
		h.started = true
	}

	if _, _, err := compileConnectedChain(tree); err != nil {
		return err
	}
	h.prevTree = tree
	h.lastTree = tree
	return nil
}

func (h *conformanceHarness) startup(ctx context.Context, sections []rpc.ConfigSection) error {
	if err := h.expectMethod(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      pluginName,
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceConnCBConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("configure: %w", err)
	}
	if err := h.expectOK(ctx, conformanceConnMethodCaps); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceConnCBShareReg, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("share-registry: %w", err)
	}
	if err := h.expectOK(ctx, conformanceConnMethodReady); err != nil {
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

func (h *conformanceHarness) reload(ctx context.Context, sections []rpc.ConfigSection) error {
	verifyRaw, err := json.Marshal(&rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return err
	}
	verifyResp, err := h.bridge.SendCallback(ctx, conformanceConnCBConfigVerify, verifyRaw)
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
		Sections: []rpc.ConfigDiffSection{{Root: pluginName}},
	})
	if err != nil {
		return err
	}
	applyResp, err := h.bridge.SendCallback(ctx, conformanceConnCBConfigApply, applyRaw)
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

	commitRaw, err := json.Marshal(map[string]any{"transaction-id": conformanceConnTxID})
	if err != nil {
		return err
	}
	if _, err := h.bridge.SendCallback(ctx, conformanceConnCBConfigCommit, commitRaw); err != nil {
		return fmt.Errorf("config-committed: %w", err)
	}
	return nil
}

func (h *conformanceHarness) Observe(context.Context) (any, error) {
	finalText, chain, err := compileConnectedChain(h.lastTree)
	if err != nil {
		return nil, err
	}
	verdict := chain.Evaluate(ribpolicy.Route{
		Prefix:    netip.MustParsePrefix("192.0.2.0/24"),
		Family:    family.IPv4Unicast,
		Source:    connectedevents.ProtocolID,
		Interface: "eth0",
	})
	_, found := h.rib.Lookup(family.IPv4Unicast, netip.MustParsePrefix("192.0.2.0/24"))
	return conformanceObservedState{
		FinalDecision: finalText,
		VerdictAction: verdict.Action,
		RouteInLocRIB: found,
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
		h.cancel()
		if h.started && h.bridge.Ready() {
			ctx, cancel := context.WithTimeout(context.Background(), conformanceConnTimeout)
			byeRaw, _ := json.Marshal(&rpc.ByeInput{Reason: "conformance-close"})
			_, _ = h.bridge.SendCallback(ctx, conformanceConnCBBye, byeRaw) //nolint:errcheck // best-effort graceful shutdown
			cancel()
		}
		h.bridge.CloseCallbacks()
		_ = h.mux.Close()
		if err := h.engineEnd.Close(); err != nil && !errors.Is(err, io.ErrClosedPipe) && !errors.Is(err, net.ErrClosed) {
			h.closeErr = err
		}
		<-h.engineDone
	})
	return h.closeErr
}

func compileConnectedChain(tree map[string]any) (string, *policy.RouteChain, error) {
	connMap, _ := tree[pluginName].(map[string]any)
	filterMap, _ := connMap["filter"].(map[string]any)
	importMap, _ := filterMap[keyImport].(map[string]any)
	finalStr, _ := importMap["final"].(string)
	var final policy.Final
	switch finalStr {
	case "accept":
		final = policy.FinalAccept
	case "deny":
		final = policy.FinalReject
	default:
		return "", nil, fmt.Errorf("connected conformance: unexpected final %q", finalStr)
	}
	chain, err := policy.CompileRouteChain("connected import", nil, final, nil)
	if err != nil {
		return "", nil, err
	}
	return finalStr, chain, nil
}
