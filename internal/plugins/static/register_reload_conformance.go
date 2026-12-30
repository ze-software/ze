// Design: docs/architecture/static-routes.md -- static reload conformance fixture
// Related: register.go -- static plugin registration and callbacks
// Related: inject.go -- routeManager and Loc-RIB integration

package static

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
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/routingtable"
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
		panic("BUG: static: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (map[string]any, map[string]any) {
	treeA := map[string]any{
		pluginName: map[string]any{
			"table": map[string]any{
				routingtable.MainTableName: map[string]any{
					"route": map[string]any{
						"10.10.0.0/24": map[string]any{
							"metric": "10",
							"next": map[string]any{
								"hop": map[string]any{
									"192.0.2.1": map[string]any{"weight": "1"},
								},
							},
						},
					},
				},
			},
		},
	}
	treeB := map[string]any{
		pluginName: map[string]any{
			"table": map[string]any{
				routingtable.MainTableName: map[string]any{
					"route": map[string]any{
						"10.10.0.0/24": map[string]any{
							"metric": "20",
							"next": map[string]any{
								"hop": map[string]any{
									"192.0.2.2": map[string]any{"weight": "1"},
								},
							},
						},
						"198.51.100.0/24": map[string]any{
							"blackhole": true,
						},
					},
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceStaticBackend struct {
	mu     sync.Mutex
	routes map[routeKey]staticRoute
}

func (b *conformanceStaticBackend) applyRoute(r staticRoute) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.routes == nil {
		b.routes = make(map[routeKey]staticRoute)
	}
	b.routes[routeKey{table: r.Table, prefix: r.Prefix}] = r
	return nil
}

func (b *conformanceStaticBackend) removeRoute(r staticRoute) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.routes, routeKey{table: r.Table, prefix: r.Prefix})
	return nil
}

func (b *conformanceStaticBackend) listRoutes() ([]installedStaticRoute, error) {
	return nil, nil
}

func (b *conformanceStaticBackend) close() error {
	return nil
}

type conformanceLocRIBPath struct {
	Prefix    string
	RouteType string
	NextHop   string
	Metric    uint32
}

type conformanceShowRow struct {
	Prefix           string
	NextHop          string
	Metric           uint64
	ForwardingAction string
}

type conformanceObservedState struct {
	LocRIBPaths []conformanceLocRIBPath
	ShowRows    []conformanceShowRow
}

type conformanceHarness struct {
	ctx        context.Context
	cancel     context.CancelFunc
	tables     *locrib.TableSet
	rm         *routeManager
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
	tables := locrib.NewTableSet()
	rm := newRouteManager(&conformanceStaticBackend{})
	rm.setLocRIB(tables.Main(), nil)
	rm.setInstanceStores(localInstanceStores(tables))

	pluginEnd, engineEnd := net.Pipe()
	h := &conformanceHarness{
		ctx:        ctx,
		cancel:     cancel,
		tables:     tables,
		rm:         rm,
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

	registerStaticCallbacksWithInit(p, h.rm, nil)
	p.OnExecuteInstanceCommand(func(instance sdk.CommandInstance, _, command string, _ []string, _ string, pipes []sdk.PipeOperation) (string, any, error) {
		return h.rm.answerShowRIB(instance, pipes)
	})
	_ = p.Run(h.ctx, &sdk.Registration{ //nolint:errcheck // loop exits on transport shutdown
		WantsConfig:        []string{pluginName, instanceRoot, iface.ConfigRoot, ni.ConfigRoot},
		RoutingDistanceKey: pluginName,
		VerifyBudget:       1,
		ApplyBudget:        2,
		Commands:           commandDecls(),
		Sends:              staticSends(),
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
			return fmt.Errorf("static conformance waiting for %s: %w", method, ctx.Err())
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
	sections, err := config.BuildPluginConfigSections(tree, []string{pluginName, instanceRoot, routingtable.ConfigRoot, iface.ConfigRoot, ni.ConfigRoot})
	if err != nil {
		return fmt.Errorf("static build sections: %w", err)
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

func (h *conformanceHarness) Observe(ctx context.Context) (any, error) {
	answer, err := h.mux.CallAnswer(ctx, conformanceCallbackExecCmd, rpc.ExecuteCommandInput{
		Serial:  "conformance",
		Command: cmdShowRIBProvider,
	})
	if err != nil {
		return nil, fmt.Errorf("static show command: %w", err)
	}
	var doc json.RawMessage
	for record := range answer.Records {
		doc = record.Item
	}
	if err := answer.Err(); err != nil {
		return nil, fmt.Errorf("static show answer: %w", err)
	}
	var envelope struct {
		Routes []struct {
			Prefix     string `json:"prefix"`
			NextHop    string `json:"next-hop"`
			Metric     uint64 `json:"metric"`
			Attributes struct {
				ForwardingAction string `json:"forwarding-action"`
			} `json:"attributes"`
		} `json:"routes"`
	}
	if err := json.Unmarshal(doc, &envelope); err != nil {
		return nil, fmt.Errorf("static decode show routes: %w", err)
	}
	showRows := make([]conformanceShowRow, 0, len(envelope.Routes))
	for _, row := range envelope.Routes {
		showRows = append(showRows, conformanceShowRow{
			Prefix:           row.Prefix,
			NextHop:          row.NextHop,
			Metric:           row.Metric,
			ForwardingAction: row.Attributes.ForwardingAction,
		})
	}
	slices.SortFunc(showRows, func(a, b conformanceShowRow) int {
		if c := cmp.Compare(a.Prefix, b.Prefix); c != 0 {
			return c
		}
		return cmp.Compare(a.NextHop, b.NextHop)
	})

	var locPaths []conformanceLocRIBPath
	for _, fam := range []family.Family{family.IPv4Unicast, family.IPv6Unicast} {
		h.tables.Main().Iterate(fam, func(prefix netip.Prefix, group locrib.PathGroup) bool {
			for i := range group.Paths {
				p := &group.Paths[i]
				nh := ""
				if p.NextHop.IsValid() {
					nh = p.NextHop.String()
				}
				locPaths = append(locPaths, conformanceLocRIBPath{
					Prefix:    prefix.String(),
					RouteType: p.RouteType.String(),
					NextHop:   nh,
					Metric:    p.Metric,
				})
			}
			return true
		})
	}
	slices.SortFunc(locPaths, func(a, b conformanceLocRIBPath) int {
		if c := cmp.Compare(a.Prefix, b.Prefix); c != 0 {
			return c
		}
		return cmp.Compare(a.NextHop, b.NextHop)
	})

	return conformanceObservedState{
		LocRIBPaths: locPaths,
		ShowRows:    showRows,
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
	h.rm.shutdown()
	_ = h.rm.closeBackend() //nolint:errcheck // best-effort in-memory backend close
	return nil
}
