// Design: docs/architecture/plugin/plugin-system.md -- registration-driven reload conformance
// Related: register.go -- runBGPEngine and plugin registration

package plugin

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

const bgpConformanceExitWait = 5 * time.Second

func init() {
	if err := registry.RegisterReloadConformance(pluginNameBGP, registry.ReloadConformanceFixture{
		Trees:      bgpConformanceTrees,
		NewHarness: newBGPConformanceHarness,
	}); err != nil {
		panic("BUG: bgp: reload conformance registration failed: " + err.Error())
	}
}

func bgpConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootBGP: map[string]any{
			bgpKeyRouterID: "10.0.0.1",
			bgpKeySession: map[string]any{
				bgpKeyASN: map[string]any{bgpKeyLocal: "65000"},
			},
			bgpKeyPeer: map[string]any{
				"edge1": map[string]any{
					bgpKeyDescription: "conformance-alpha",
					bgpKeyConnection: map[string]any{
						bgpKeyLocal:  map[string]any{"ip": "127.0.0.1", "accept": "false"},
						bgpKeyRemote: map[string]any{"ip": "192.0.2.1", "connect": "true"},
					},
					bgpKeySession: map[string]any{
						bgpKeyASN: map[string]any{bgpKeyRemote: "65001"},
					},
					"timer": map[string]any{
						"receive-hold-time": "90",
					},
				},
			},
		},
	}
	treeB = map[string]any{
		configRootBGP: map[string]any{
			bgpKeyRouterID: "10.0.0.2",
			bgpKeySession: map[string]any{
				bgpKeyASN: map[string]any{bgpKeyLocal: "65000"},
			},
			bgpKeyPeer: map[string]any{
				"edge2": map[string]any{
					bgpKeyDescription: "conformance-beta",
					bgpKeyConnection: map[string]any{
						bgpKeyLocal:  map[string]any{"ip": "127.0.0.1", "accept": "false"},
						bgpKeyRemote: map[string]any{"ip": "192.0.2.2", "connect": "true"},
					},
					bgpKeySession: map[string]any{
						bgpKeyASN: map[string]any{bgpKeyRemote: "65002"},
					},
					"timer": map[string]any{
						"receive-hold-time": "30",
					},
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceBGPServer struct {
	*pluginserver.Server
	coord    *plugin.Coordinator
	selected map[string]any
}

func (s *conformanceBGPServer) ReactorAny() any {
	return s.coord
}

func (s *conformanceBGPServer) ConfigurationFor(net.Conn) (map[string]any, error) {
	return s.selected, nil
}

func (*conformanceBGPServer) ConfiguresCandidate(net.Conn) bool { return false }

type bgpObservedPeer struct {
	Name            string
	Address         string
	LocalAS         uint32
	PeerAS          string
	RouterID        uint32
	ReceiveHoldTime time.Duration
	Connect         bool
	Accept          bool
	Description     string
}

type bgpConformanceHarness struct {
	mu         sync.Mutex
	started    bool
	closed     bool
	coord      *plugin.Coordinator
	srv        *pluginserver.Server
	prevRegSrv registry.PluginServerAccessor
	prevBGPSrv registry.PluginServerAccessor
	prevBGPEB  ze.EventBus
	mux        *rpc.MuxConn
	bridge     *rpc.DirectBridge
	engineEnd  net.Conn
	pluginEnd  net.Conn
	exited     chan int
	txSeq      int
}

func newBGPConformanceHarness() (registry.ReloadConformanceHarness, error) {
	return &bgpConformanceHarness{}, nil
}

func (h *bgpConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return errors.New("bgp conformance harness is closed")
	}
	if !h.started {
		return h.startLocked(ctx, tree)
	}
	return h.reloadLocked(ctx, tree)
}

func (h *bgpConformanceHarness) Observe(_ context.Context) (any, error) {
	h.mu.Lock()
	coord := h.coord
	h.mu.Unlock()
	if coord == nil {
		return nil, errors.New("bgp conformance harness has not been started")
	}
	peers := coord.Peers()
	out := make([]bgpObservedPeer, 0, len(peers))
	for i := range peers {
		p := &peers[i]
		out = append(out, bgpObservedPeer{
			Name:            p.Name,
			Address:         p.AddressStr,
			LocalAS:         p.LocalAS,
			PeerAS:          p.PeerAS.String(),
			RouterID:        p.RouterID,
			ReceiveHoldTime: p.ReceiveHoldTime,
			Connect:         p.Connect,
			Accept:          p.Accept,
			Description:     p.Description,
		})
	}
	slices.SortFunc(out, func(a, b bgpObservedPeer) int {
		if c := cmp.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return cmp.Compare(a.Address, b.Address)
	})
	return out, nil
}

func (h *bgpConformanceHarness) Close() error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	started := h.started
	bridge := h.bridge
	mux := h.mux
	engineEnd := h.engineEnd
	pluginEnd := h.pluginEnd
	exited := h.exited
	srv := h.srv
	prevRegSrv := h.prevRegSrv
	prevBGPSrv := h.prevBGPSrv
	prevBGPEB := h.prevBGPEB
	h.mu.Unlock()

	if !started {
		return nil
	}

	if bridge != nil {
		bridge.CloseCallbacks()
	}
	if mux != nil {
		_ = mux.Close() //nolint:errcheck // harness teardown: plugin side may have already closed
	}
	if engineEnd != nil {
		_ = engineEnd.Close() //nolint:errcheck // harness teardown
	}
	if pluginEnd != nil {
		_ = pluginEnd.Close() //nolint:errcheck // harness teardown
	}

	var exitErr error
	if exited != nil {
		select {
		case <-exited:
		case <-time.After(bgpConformanceExitWait):
			exitErr = errors.New("bgp conformance harness: engine did not exit after connection close")
		}
	}
	if bridge != nil {
		bridge.StopDispatch()
		bridge.WaitDispatch()
	}
	if srv != nil {
		srv.Stop()
		waitCtx, cancel := context.WithTimeout(context.Background(), bgpConformanceExitWait)
		if waitErr := srv.Wait(waitCtx); waitErr != nil {
			exitErr = errors.Join(exitErr, waitErr)
		}
		cancel()
	}

	registry.SetPluginServer(prevRegSrv)
	bgpMu.Lock()
	bgpServer = prevBGPSrv
	bgpEventBus = prevBGPEB
	bgpMu.Unlock()

	return exitErr
}

func (h *bgpConformanceHarness) runEngineWorker(conn net.Conn) {
	h.exited <- runBGPEngine(conn)
}

func (h *bgpConformanceHarness) startLocked(ctx context.Context, tree map[string]any) error {
	coord := plugin.NewCoordinator(map[string]any{})
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, coord)
	if err != nil {
		return fmt.Errorf("bgp conformance: create plugin server: %w", err)
	}

	prevRegSrv := registry.GetPluginServer()
	registry.SetPluginServer(srv)
	bgpMu.Lock()
	prevBGPSrv := bgpServer
	prevBGPEB := bgpEventBus
	bgpServer = &conformanceBGPServer{Server: srv, coord: coord, selected: tree}
	bgpEventBus = nil
	bgpMu.Unlock()

	pluginEnd, engineEnd := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(_ context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
		switch method {
		case rpc.MethodEmitEvent:
			return json.Marshal(&rpc.EmitEventOutput{})
		case rpc.MethodReportIssue:
			return json.RawMessage("{}"), nil
		case rpc.MethodMetricsPublish:
			return json.Marshal(&rpc.MetricsPublishOutput{})
		default:
			return nil, fmt.Errorf("bgp conformance: unexpected engine RPC %q", method)
		}
	})
	bridged := rpc.NewBridgedConn(pluginEnd, bridge)
	mux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	exited := make(chan int, 1)

	h.started = true
	h.coord = coord
	h.srv = srv
	h.prevRegSrv = prevRegSrv
	h.prevBGPSrv = prevBGPSrv
	h.prevBGPEB = prevBGPEB
	h.mux = mux
	h.bridge = bridge
	h.engineEnd = engineEnd
	h.pluginEnd = pluginEnd
	h.exited = exited

	go h.runEngineWorker(bridged)

	if err := h.expectAndAnswer(ctx, mux, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
		return err
	}
	sections, err := bgpConformanceSections(tree)
	if err != nil {
		return err
	}
	if _, err := mux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("bgp conformance: configure: %w", err)
	}
	if err := h.expectAndAnswer(ctx, mux, "ze-plugin-engine:declare-capabilities", nil); err != nil {
		return err
	}
	if _, err := mux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{Commands: []rpc.RegistryCommand{}}); err != nil {
		return fmt.Errorf("bgp conformance: share-registry: %w", err)
	}
	if err := h.expectAndAnswer(ctx, mux, "ze-plugin-engine:ready", nil); err != nil {
		return err
	}
	if _, err := bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("bgp conformance: runtime-ready: %w", err)
	}
	return nil
}

func (h *bgpConformanceHarness) reloadLocked(ctx context.Context, tree map[string]any) error {
	sections, err := bgpConformanceSections(tree)
	if err != nil {
		return err
	}
	verifyRaw, err := h.callBridge(ctx, "ze-plugin-callback:config-verify", &rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("bgp conformance: config-verify: %w", err)
	}
	var verifyOut rpc.ConfigVerifyOutput
	if err := json.Unmarshal(verifyRaw, &verifyOut); err != nil {
		return fmt.Errorf("bgp conformance: decode config-verify: %w", err)
	}
	if verifyOut.Error != "" {
		return errors.New(verifyOut.Error)
	}

	bgpData, err := bgpConformanceSectionData(tree)
	if err != nil {
		return err
	}
	h.txSeq++
	var tb textbuf.Buffer
	txID := tb.Str("bgp-conf-").Int(int64(h.txSeq)).String()

	applyRaw, err := h.callBridge(ctx, "ze-plugin-callback:config-apply", &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRootBGP, Changed: bgpData}},
	})
	if err != nil {
		return fmt.Errorf("bgp conformance: config-apply: %w", err)
	}
	var applyOut rpc.ConfigApplyOutput
	if err := json.Unmarshal(applyRaw, &applyOut); err != nil {
		return fmt.Errorf("bgp conformance: decode config-apply: %w", err)
	}
	if applyOut.Error != "" {
		return errors.New(applyOut.Error)
	}

	if _, err := h.callBridge(ctx, "ze-plugin-callback:config-committed", map[string]string{"transaction-id": txID}); err != nil {
		return fmt.Errorf("bgp conformance: config-committed: %w", err)
	}
	return nil
}

func (h *bgpConformanceHarness) callBridge(ctx context.Context, method string, params any) (json.RawMessage, error) {
	body, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	return h.bridge.SendCallback(ctx, method, body)
}

func (h *bgpConformanceHarness) expectAndAnswer(ctx context.Context, mux *rpc.MuxConn, want string, result any) error {
	select {
	case req, ok := <-mux.Requests():
		if !ok {
			return fmt.Errorf("bgp conformance: closed before %s", want)
		}
		if req.Method != want {
			return fmt.Errorf("bgp conformance: got %s, want %s", req.Method, want)
		}
		if result == nil {
			return mux.SendOK(ctx, req.ID)
		}
		return mux.SendResult(ctx, req.ID, result)
	case <-ctx.Done():
		return fmt.Errorf("bgp conformance: waiting for %s: %w", want, ctx.Err())
	}
}

func bgpConformanceSectionData(tree map[string]any) (string, error) {
	rawBGP, ok := tree[configRootBGP]
	if !ok {
		return "", fmt.Errorf("bgp conformance: missing %q root", configRootBGP)
	}
	data, err := json.Marshal(map[string]any{configRootBGP: rawBGP})
	if err != nil {
		return "", fmt.Errorf("bgp conformance: marshal bgp section: %w", err)
	}
	return string(data), nil
}

func bgpConformanceSections(tree map[string]any) ([]rpc.ConfigSection, error) {
	bgpData, err := bgpConformanceSectionData(tree)
	if err != nil {
		return nil, err
	}
	return []rpc.ConfigSection{
		{Root: configRootBGP, Data: bgpData},
		{Root: "bfd", Data: "{}"},
		{Root: "policy", Data: "{}"},
	}, nil
}
