// Design: docs/architecture/static-routes.md -- routing-table reload conformance fixture
// Related: register.go -- routing-table plugin registration and config transaction
// Related: rule_reconcile.go -- standalone routing rule reconciler

package routingtable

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
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/iprule"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	rt "github.com/ze-software/ze/internal/core/routingtable"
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
		panic("BUG: routing-table: reload conformance registration failed: " + err.Error())
	}
}

const conformanceTableRed = "red"

func conformanceTrees() (map[string]any, map[string]any) {
	treeA := map[string]any{
		rt.ConfigRoot: map[string]any{
			rt.TableListKey: map[string]any{
				conformanceTableRed: map[string]any{"id": "100"},
			},
			rt.RuleListKey: map[string]any{
				"rule-red": map[string]any{
					colPriority:    "1100",
					limitKeyFamily: familyNameIPv4,
					colMark:        "0x1",
					limitKeyTable:  conformanceTableRed,
				},
			},
		},
	}
	treeB := map[string]any{
		rt.ConfigRoot: map[string]any{
			rt.TableListKey: map[string]any{
				conformanceTableRed: map[string]any{"id": "100"},
				"blue":              map[string]any{"id": "200"},
			},
			rt.RuleListKey: map[string]any{
				"rule-red": map[string]any{
					colPriority:    "1100",
					limitKeyFamily: familyNameIPv4,
					colMark:        "0x1",
					limitKeyTable:  conformanceTableRed,
				},
				"rule-blue": map[string]any{
					colPriority:    "1200",
					limitKeyFamily: familyNameIPv4,
					colMark:        "0x2",
					limitKeyTable:  "blue",
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceTableEntry struct {
	Name string
	ID   uint32
}

type conformanceObservedState struct {
	Tables         []conformanceTableEntry
	ShowRules      []showRoutingRuleRow
	InstalledMarks []iprule.Mark
}

type conformanceHarness struct {
	ctx        context.Context
	cancel     context.CancelFunc
	prevReg    *rt.Registry
	pluginEnd  net.Conn
	engineEnd  net.Conn
	mux        *rpc.MuxConn
	reconciler *routingRuleReconciler
	state      *routingTableState
	marksMu    sync.Mutex
	marks      map[iprule.Mark]struct{}
	serveDone  chan struct{}
	pluginDone chan struct{}
	seen       chan string
	started    bool
	closed     bool
}

func newConformanceHarness() (registry.ReloadConformanceHarness, error) {
	ctx, cancel := context.WithCancel(context.Background())
	pluginEnd, engineEnd := net.Pipe()
	h := &conformanceHarness{
		ctx:        ctx,
		cancel:     cancel,
		prevReg:    GetRegistry(),
		pluginEnd:  pluginEnd,
		engineEnd:  engineEnd,
		mux:        rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		marks:      make(map[iprule.Mark]struct{}),
		serveDone:  make(chan struct{}),
		pluginDone: make(chan struct{}),
		seen:       make(chan string, 32),
	}
	h.reconciler = &routingRuleReconciler{
		addRule: func(m iprule.Mark) error {
			h.marksMu.Lock()
			h.marks[m] = struct{}{}
			h.marksMu.Unlock()
			return nil
		},
		removeRule: func(m iprule.Mark) error {
			h.marksMu.Lock()
			delete(h.marks, m)
			h.marksMu.Unlock()
			return nil
		},
	}
	h.state = newRoutingTableState(h.reconciler)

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

	newRoutingTableConfigTxWithState(h.state).Register(p)
	p.OnExecuteCommand(func(_, cmdName string, _ []string, _ string, pipe []sdk.PipeOperation) (string, any, error) {
		return handleCommand(h.state, cmdName, pipe)
	})
	_ = p.Run(h.ctx, &sdk.Registration{ //nolint:errcheck // loop exits on transport shutdown
		WantsConfig:  []string{rt.ConfigRoot, ni.ConfigRoot},
		VerifyBudget: 1,
		ApplyBudget:  2,
		Commands:     commandDecls(),
		Pipes:        pipeDecls(),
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
			return fmt.Errorf("routing-table conformance waiting for %s: %w", method, ctx.Err())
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
	sections, err := config.BuildPluginConfigSections(tree, []string{rt.ConfigRoot, ni.ConfigRoot})
	if err != nil {
		return fmt.Errorf("routing-table build sections: %w", err)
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
	answer, err := h.mux.CallAnswer(ctx, conformanceCallbackExecCmd, rpc.ExecuteCommandInput{
		Serial:  "conformance",
		Command: cmdShowRoutingRule,
	})
	if err != nil {
		return nil, fmt.Errorf("routing-table show command: %w", err)
	}
	var doc json.RawMessage
	for record := range answer.Records {
		doc = record.Item
	}
	if err := answer.Err(); err != nil {
		return nil, fmt.Errorf("routing-table show answer: %w", err)
	}
	var rules []showRoutingRuleRow
	if len(doc) > 0 {
		if err := json.Unmarshal(doc, &rules); err != nil {
			return nil, fmt.Errorf("routing-table decode show rules: %w", err)
		}
	}
	slices.SortFunc(rules, func(a, b showRoutingRuleRow) int {
		if c := cmp.Compare(a.Family, b.Family); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Priority, b.Priority); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})

	snap := h.state.snapshotTables()
	reg := GetRegistry()
	tables := make([]conformanceTableEntry, 0, len(snap))
	for _, name := range slices.Sorted(maps.Keys(snap)) {
		id := snap[name]
		if reg != nil {
			if resolved, rerr := reg.Resolve(name); rerr == nil {
				id = resolved
			}
		}
		tables = append(tables, conformanceTableEntry{Name: name, ID: id})
	}

	h.marksMu.Lock()
	marks := make([]iprule.Mark, 0, len(h.marks))
	for m := range h.marks {
		marks = append(marks, m)
	}
	h.marksMu.Unlock()
	slices.SortFunc(marks, func(a, b iprule.Mark) int {
		if c := cmp.Compare(a.Family, b.Family); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Priority, b.Priority); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Table, b.Table); c != 0 {
			return c
		}
		return cmp.Compare(a.Mark, b.Mark)
	})

	return conformanceObservedState{
		Tables:         tables,
		ShowRules:      rules,
		InstalledMarks: marks,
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
	h.reconciler.shutdown()
	SetRegistry(h.prevReg)
	return nil
}
