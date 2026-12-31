// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- RSVP-TE reload conformance fixture
// Related: register.go -- RSVP-TE plugin registration and config transaction state
// Related: transport.go -- Transport interface seam for fake signaling transport

package rsvpte

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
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
	if err := registry.RegisterReloadConformance(Namespace, registry.ReloadConformanceFixture{
		Trees:      conformanceTrees,
		NewHarness: newConformanceHarness,
	}); err != nil {
		panic("BUG: rsvp-te: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (map[string]any, map[string]any) {
	treeA := map[string]any{
		Namespace: map[string]any{
			"router-id":          "10.0.0.1",
			"refresh-period":     "30",
			"refresh-multiplier": "3",
			fieldInterface: map[string]any{
				"eth0": map[string]any{
					fieldMaxBandwidth:           "1000000000",
					fieldMaxReservableBandwidth: "800000000",
					fieldAddress:                "10.0.1.1/24",
				},
			},
			"tunnel": map[string]any{
				"t1": map[string]any{
					fieldDestination: "10.0.0.9",
					fieldTunnelID:    "1",
					fieldBandwidth:   "100000000",
					fieldExplicitRoute: map[string]any{
						"1": map[string]any{fieldAddress: "10.0.0.9/32", fieldType: eroTypeStrict},
					},
				},
			},
		},
	}
	treeB := map[string]any{
		Namespace: map[string]any{
			"router-id":          "10.0.0.1",
			"refresh-period":     "15",
			"refresh-multiplier": "4",
			fieldInterface: map[string]any{
				"eth0": map[string]any{
					fieldMaxBandwidth:           "1000000000",
					fieldMaxReservableBandwidth: "800000000",
					fieldAddress:                "10.0.1.1/24",
				},
				"eth1": map[string]any{
					fieldMaxBandwidth:           "2000000000",
					fieldMaxReservableBandwidth: "1500000000",
					fieldAddress:                "10.0.2.1/24",
				},
			},
			"tunnel": map[string]any{
				"t1": map[string]any{
					fieldDestination: "10.0.0.9",
					fieldTunnelID:    "1",
					fieldBandwidth:   "100000000",
					fieldExplicitRoute: map[string]any{
						"1": map[string]any{fieldAddress: "10.0.0.9/32", fieldType: eroTypeStrict},
					},
				},
				"t2": map[string]any{
					fieldDestination: "10.0.0.8",
					fieldTunnelID:    "2",
					fieldBandwidth:   "200000000",
					fieldExplicitRoute: map[string]any{
						"1": map[string]any{fieldAddress: "10.0.0.8/32", fieldType: eroTypeStrict},
					},
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceRSVPTransport struct {
	localAddr netip.Addr
	recvCh    chan Packet
	closeOnce sync.Once
}

func newConformanceRSVPTransport(localAddr netip.Addr) *conformanceRSVPTransport {
	return &conformanceRSVPTransport{
		localAddr: localAddr,
		recvCh:    make(chan Packet),
	}
}

func (t *conformanceRSVPTransport) Send(netip.Addr, []byte) error    { return nil }
func (t *conformanceRSVPTransport) SendPath(PathRoute, []byte) error { return nil }
func (t *conformanceRSVPTransport) LocalAddresses() ([]InterfaceAddress, error) {
	return []InterfaceAddress{{Address: t.localAddr, Up: true, MTU: 1500}}, nil
}
func (t *conformanceRSVPTransport) ResolveRoute(target netip.Prefix, destination netip.Addr, _ uint32) (RouteInfo, error) {
	next := target.Addr()
	if target.Contains(destination) {
		next = destination
	}
	return RouteInfo{NextHop: next, Lookup: next, MTU: 1500}, nil
}
func (t *conformanceRSVPTransport) Recv() <-chan Packet { return t.recvCh }
func (t *conformanceRSVPTransport) Close() error {
	t.closeOnce.Do(func() { close(t.recvCh) })
	return nil
}

type conformanceInterfaceRow struct {
	Name              string  `json:"name"`
	MaxBandwidth      float64 `json:"max-bandwidth"`
	MaxReservable     float64 `json:"max-reservable"`
	ReservedBandwidth float64 `json:"reserved-bandwidth"`
	Available         float64 `json:"available-bandwidth"`
}

type conformanceTunnelRow struct {
	TunnelEndpoint string  `json:"tunnel-endpoint"`
	TunnelID       uint16  `json:"tunnel-id"`
	State          string  `json:"state"`
	Bandwidth      float64 `json:"bandwidth"`
	EROHops        int     `json:"ero-hops"`
}

type conformanceObservedState struct {
	Interfaces []conformanceInterfaceRow
	Tunnels    []conformanceTunnelRow
}

type conformanceHarness struct {
	ctx        context.Context
	cancel     context.CancelFunc
	lspTable   *lspTable
	admission  *admissionController
	tx         *rsvpteTxState
	pluginEnd  net.Conn
	engineEnd  net.Conn
	mux        *rpc.MuxConn
	serveDone  chan struct{}
	pluginDone chan struct{}
	seen       chan string
	started    bool
	closed     bool
}

func newConformanceHarness() (registry.ReloadConformanceHarness, error) {
	ctx, cancel := context.WithCancel(context.Background())
	lspTable := newLSPTable()
	admission := newAdmissionController()
	tx := newRSVPTETxState(logger(), lspTable, admission)

	pluginEnd, engineEnd := net.Pipe()
	h := &conformanceHarness{
		ctx:        ctx,
		cancel:     cancel,
		lspTable:   lspTable,
		admission:  admission,
		tx:         tx,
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
	p := sdk.NewWithConn(Namespace, h.pluginEnd)
	defer func() { _ = p.Close() }() //nolint:errcheck // shutdown cleanup

	log := logger()
	var workers sync.WaitGroup
	var workersMu sync.Mutex
	var stopWorkers context.CancelFunc
	var issues *issuequeue.Queue
	var activated bool

	defer func() {
		workersMu.Lock()
		stop := stopWorkers
		queue := issues
		workersMu.Unlock()
		if stop != nil {
			stop()
		}
		workers.Wait()
		if running := h.tx.detachEngine(); running != nil {
			running.shutdown()
		}
		if queue != nil {
			queue.Stop()
		}
	}()

	p.OnConfigVerify(h.tx.verify)
	p.OnConfigure(h.tx.configure)
	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error { return h.tx.apply() })
	p.OnConfigRollback(func(_ string) error { return h.tx.rollback() })

	p.OnRoutingActivate(func(actCtx context.Context) error {
		workersMu.Lock()
		if activated {
			workersMu.Unlock()
			return nil
		}
		cfg := h.tx.currentConfig()
		if !cfg.RouterID.IsValid() {
			activated = true
			workersMu.Unlock()
			return nil
		}
		runCtx := actCtx
		var cancelWorkers context.CancelFunc
		actCtx, cancelWorkers = context.WithCancel(actCtx) //nolint:gosec // deferred cleanup calls stopWorkers
		stopWorkers = cancelWorkers
		issues = issuequeue.Start(p)
		reports := issues
		activated = true
		workersMu.Unlock()

		act := &rsvpteActivation{
			runCtx:    runCtx,
			ctx:       actCtx,
			plugin:    p,
			bus:       nil,
			tx:        h.tx,
			lspTable:  h.lspTable,
			admission: h.admission,
			reports:   reports,
			workers:   &workers,
			log:       log,
		}
		activateRSVPTE(act, func(addr netip.Addr) (Transport, error) {
			return newConformanceRSVPTransport(addr), nil
		}, 0)
		workers.Go(func() { runRefreshLoop(actCtx, log, h.lspTable, cfg, h.tx.currentEngine) })
		workers.Go(func() { runCleanupLoop(actCtx, log, h.lspTable, cfg, h.tx.currentEngine) })
		return nil
	})

	p.OnExecuteCommand(func(_, command string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
		switch command {
		case cmdShowLSP:
			return cmdDone, showSessions(h.lspTable), nil
		case cmdShowInterface:
			return cmdDone, showInterfaces(h.admission), nil
		case cmdShowTunnel:
			return cmdDone, showTunnels(h.lspTable), nil
		case cmdShowFastReroute:
			return cmdDone, showFastReroute(h.lspTable), nil
		default:
			return rpc.StatusError, "", opererr.New(
				"unknown command: "+command,
				"rsvp-te handles only its declared show commands",
				"run show rsvp-te lsp",
			)
		}
	})

	_ = p.Run(h.ctx, &sdk.Registration{ //nolint:errcheck // loop exits on transport shutdown
		WantsConfig:        []string{Namespace},
		RoutingDistanceKey: Namespace,
		VerifyBudget:       1,
		ApplyBudget:        1,
		Commands:           commandDecls(),
		Sends:              rsvpteSends(),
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
			return fmt.Errorf("rsvp-te conformance waiting for %s: %w", method, ctx.Err())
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
	sections, err := config.BuildPluginConfigSections(tree, []string{Namespace, policy.RootName})
	if err != nil {
		return fmt.Errorf("rsvp-te build sections: %w", err)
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
		return fmt.Errorf("rsvp-te %s: %w", cmd, err)
	}
	var doc json.RawMessage
	for record := range answer.Records {
		doc = record.Item
	}
	if err := answer.Err(); err != nil {
		return fmt.Errorf("rsvp-te %s answer: %w", cmd, err)
	}
	if err := json.Unmarshal(doc, out); err != nil {
		return fmt.Errorf("rsvp-te %s decode: %w", cmd, err)
	}
	return nil
}

func (h *conformanceHarness) Observe(ctx context.Context) (any, error) {
	var ifaces []conformanceInterfaceRow
	if err := h.queryCommand(ctx, cmdShowInterface, &ifaces); err != nil {
		return nil, err
	}
	slices.SortFunc(ifaces, func(a, b conformanceInterfaceRow) int {
		return cmp.Compare(a.Name, b.Name)
	})

	var tunnels []conformanceTunnelRow
	if err := h.queryCommand(ctx, cmdShowTunnel, &tunnels); err != nil {
		return nil, err
	}
	slices.SortFunc(tunnels, func(a, b conformanceTunnelRow) int {
		if c := cmp.Compare(a.TunnelEndpoint, b.TunnelEndpoint); c != 0 {
			return c
		}
		return cmp.Compare(a.TunnelID, b.TunnelID)
	})

	return conformanceObservedState{
		Interfaces: ifaces,
		Tunnels:    tunnels,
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
	return nil
}
