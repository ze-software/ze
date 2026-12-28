package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// Operation labels for the tests in this package. The server names no label:
// one belongs to the component that emits it, so a test that needs one spells
// its own.
const (
	testOpAddPeer     rpc.ConfigOperationType = "add-peer"
	testOpAddAddress  rpc.ConfigOperationType = "add-address"
	testOpSetProperty rpc.ConfigOperationType = "set-property"
)

// testResourceSysctl is the resource kind the operation-path tests below
// target. The kind is free text on the wire, and the core names only the five
// its own decomposers emit. A test that needs another one spells it here.
const testResourceSysctl rpc.ResourceKind = "sysctl"

// mockReloadReactor implements the GetConfigTree/SetConfigTree subset of ReactorLifecycle.
// Embeds mockReactor (from handler_test.go) for all other interface methods.
type mockReloadReactor struct {
	mockReactor
	mu         sync.Mutex
	tree       map[string]any
	setTree    map[string]any
	verifyTree map[string]any
	applyTree  map[string]any
}

func (m *mockReloadReactor) GetConfigTree() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tree
}

// ReloadRunning answers the running config: the mock keeps no runtime state across a reload.
func (m *mockReloadReactor) ReloadRunning(map[string]any) map[string]any { return m.GetConfigTree() }

func (m *mockReloadReactor) SetConfigTree(tree map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.setTree = tree
}

func (m *mockReloadReactor) VerifyConfig(tree map[string]any) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.verifyTree = tree
	return nil
}

func (m *mockReloadReactor) ApplyConfigDiff(tree map[string]any) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.applyTree = tree
	return nil
}

// mockPluginResponder runs a goroutine that reads RPCs from a PluginConn
// and responds with pre-configured verify/apply/rollback results. The
// TxCoordinator path drives the same RPCs through its engine-side RPC
// bridge, so these mocks exercise both the legacy and the coordinator
// path uniformly.
//
// The responder captures the Sections payload sent to config-verify and
// the DiffSections payload sent to config-apply so tests can assert the
// plugin receives the correct candidate data (not diff-shaped JSON as the
// earlier bridge implementation accidentally sent).
type mockPluginResponder struct {
	pluginConn       *ipc.PluginConn
	pluginName       string // label recorded by orderRecorder on apply
	verifyResp       *rpc.ConfigVerifyOutput
	applyResp        *rpc.ConfigApplyOutput
	ignoreCommitted  bool // never answer config-committed, as a stuck event loop
	opDecomposeResp  *rpc.ConfigOperationDecomposeOutput
	opVerifyResp     *rpc.ConfigOperationVerifyOutput
	opApplyResp      *rpc.ConfigOperationApplyOutput
	opRollbackResp   *rpc.ConfigOperationRollbackOutput
	opCommitResp     *rpc.ConfigOperationCommitOutput
	rollbackErr      error  // non-nil → SendError on rollback (CodeBroken path)
	completeErr      error  // non-nil → SendError on config-complete
	beforeVerifyRsp  func() // Called BEFORE verify response is sent (blocks coordinator)
	beforeApplyRsp   func() // Called BEFORE apply response is sent (blocks coordinator)
	verifyCalls      int
	applyCalls       int
	opDecomposeCalls int
	opVerifyCalls    int
	opApplyCalls     int
	opRollbackCalls  int
	opCommitCalls    int
	rollbackCalls    int
	committedCalls   int
	verifySections   []rpc.ConfigSection     // last verify payload
	applySections    []rpc.ConfigDiffSection // last apply payload
	opDecomposeInput rpc.ConfigOperationDecomposeInput
	opVerifyInput    rpc.ConfigOperationVerifyInput
	opApplyInput     rpc.ConfigOperationApplyInput
	opRollbackInput  rpc.ConfigOperationRollbackInput
	opCommitInput    rpc.ConfigOperationCommitInput
	order            *orderRecorder // optional ordering trace
	// trace, when set, records each config-rollback and config-complete the
	// plugin receives, in arrival order, as "rollback:<name>" and
	// "complete:<name>:<accepted>".
	trace          *orderRecorder
	completeInputs []rpc.ConfigCompleteInput
	mu             sync.Mutex
}

// orderRecorder tracks the sequence in which plugins receive config-apply
// RPCs. Multiple responders share one recorder via mockPluginResponder.order
// so tests can assert cross-plugin apply ordering.
type orderRecorder struct {
	mu    sync.Mutex
	calls []string
}

func (r *orderRecorder) record(label string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, label)
}

func (r *orderRecorder) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.calls))
	copy(out, r.calls)
	return out
}

func (m *mockPluginResponder) start(ctx context.Context) {
	go func() {
		for {
			req, err := m.pluginConn.ReadRequest(ctx)
			if err != nil {
				return
			}

			m.mu.Lock()
			switch req.Method {
			case "ze-plugin-callback:config-verify":
				m.verifyCalls++
				var in rpc.ConfigVerifyInput
				if len(req.Params) > 0 {
					if uerr := json.Unmarshal(req.Params, &in); uerr == nil {
						m.verifySections = append([]rpc.ConfigSection(nil), in.Sections...)
					}
				}
				resp := m.verifyResp
				if resp == nil {
					resp = &rpc.ConfigVerifyOutput{Status: rpc.StatusOK}
				}
				// Hook runs BEFORE sending the response — the coordinator's
				// SendConfigVerify blocks until it reads this response, so any
				// state change in the hook is visible before the pre-apply check.
				if m.beforeVerifyRsp != nil {
					fn := m.beforeVerifyRsp
					m.mu.Unlock()
					fn()
					m.mu.Lock()
				}
				_ = m.pluginConn.SendResult(ctx, req.ID, resp)

			case "ze-plugin-callback:config-apply":
				m.applyCalls++
				var in rpc.ConfigApplyInput
				if len(req.Params) > 0 {
					if uerr := json.Unmarshal(req.Params, &in); uerr == nil {
						m.applySections = append([]rpc.ConfigDiffSection(nil), in.Sections...)
					}
				}
				if m.order != nil {
					m.order.record(m.pluginName)
				}
				resp := m.applyResp
				if resp == nil {
					resp = &rpc.ConfigApplyOutput{Status: rpc.StatusOK}
				}
				// Hook runs BEFORE sending the response, as beforeVerifyRsp:
				// the bridge installed the staged capabilities before this
				// apply's RPC, so the hook sees the installed store.
				if m.beforeApplyRsp != nil {
					fn := m.beforeApplyRsp
					m.mu.Unlock()
					fn()
					m.mu.Lock()
				}
				_ = m.pluginConn.SendResult(ctx, req.ID, resp)

			case "ze-plugin-callback:config-operation-decompose":
				m.opDecomposeCalls++
				if len(req.Params) > 0 {
					_ = json.Unmarshal(req.Params, &m.opDecomposeInput)
				}
				resp := m.opDecomposeResp
				if resp == nil {
					resp = &rpc.ConfigOperationDecomposeOutput{Status: rpc.StatusOK}
				}
				_ = m.pluginConn.SendResult(ctx, req.ID, resp)

			case "ze-plugin-callback:config-operation-verify":
				m.opVerifyCalls++
				if len(req.Params) > 0 {
					_ = json.Unmarshal(req.Params, &m.opVerifyInput)
				}
				resp := m.opVerifyResp
				if resp == nil {
					resp = &rpc.ConfigOperationVerifyOutput{Status: rpc.StatusOK}
				}
				_ = m.pluginConn.SendResult(ctx, req.ID, resp)

			case "ze-plugin-callback:config-operation-apply":
				m.opApplyCalls++
				if len(req.Params) > 0 {
					_ = json.Unmarshal(req.Params, &m.opApplyInput)
				}
				// The operation id rather than the plugin name: the executor
				// applies operations one at a time in the order the solver
				// produced, and that order is what an ordering test reads.
				if m.order != nil {
					m.order.record(m.opApplyInput.Operation.ID)
				}
				resp := m.opApplyResp
				if resp == nil {
					resp = &rpc.ConfigOperationApplyOutput{Status: rpc.StatusOK}
				}
				_ = m.pluginConn.SendResult(ctx, req.ID, resp)

			case "ze-plugin-callback:config-operation-rollback":
				m.opRollbackCalls++
				if len(req.Params) > 0 {
					_ = json.Unmarshal(req.Params, &m.opRollbackInput)
				}
				resp := m.opRollbackResp
				if resp == nil {
					resp = &rpc.ConfigOperationRollbackOutput{Status: rpc.StatusOK}
				}
				_ = m.pluginConn.SendResult(ctx, req.ID, resp)

			case "ze-plugin-callback:config-operation-commit":
				m.opCommitCalls++
				if len(req.Params) > 0 {
					_ = json.Unmarshal(req.Params, &m.opCommitInput)
				}
				resp := m.opCommitResp
				if resp == nil {
					resp = &rpc.ConfigOperationCommitOutput{Status: rpc.StatusOK}
				}
				_ = m.pluginConn.SendResult(ctx, req.ID, resp)

			case "ze-plugin-callback:config-rollback":
				m.rollbackCalls++
				if m.trace != nil {
					m.trace.record("rollback:" + m.pluginName)
				}
				if m.rollbackErr != nil {
					_ = m.pluginConn.SendError(ctx, req.ID, m.rollbackErr.Error())
				} else {
					_ = m.pluginConn.SendResult(ctx, req.ID, nil)
				}

			case "ze-plugin-callback:config-committed":
				m.committedCalls++
				if !m.ignoreCommitted {
					_ = m.pluginConn.SendResult(ctx, req.ID, nil)
				}

			case "ze-plugin-callback:config-complete":
				var in rpc.ConfigCompleteInput
				if len(req.Params) > 0 {
					_ = json.Unmarshal(req.Params, &in)
				}
				m.completeInputs = append(m.completeInputs, in)
				if m.trace != nil {
					m.trace.record("complete:" + m.pluginName + ":" + strconv.FormatBool(in.Accepted))
				}
				if m.completeErr != nil {
					_ = m.pluginConn.SendError(ctx, req.ID, m.completeErr.Error())
				} else {
					_ = m.pluginConn.SendResult(ctx, req.ID, rpc.ConfigCompleteOutput{
						TransactionID: in.TransactionID, Accepted: in.Accepted, Status: rpc.StatusOK,
					})
				}

			default:
				_ = m.pluginConn.SendResult(ctx, req.ID, nil)
			}
			m.mu.Unlock()
		}
	}()
}

func (m *mockPluginResponder) getVerifyCalls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.verifyCalls
}

func (m *mockPluginResponder) getApplyCalls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.applyCalls
}

func (m *mockPluginResponder) getOperationDecomposeCalls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.opDecomposeCalls
}

func (m *mockPluginResponder) getOperationVerifyCalls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.opVerifyCalls
}

func (m *mockPluginResponder) getOperationApplyCalls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.opApplyCalls
}

func (m *mockPluginResponder) getOperationRollbackCalls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.opRollbackCalls
}

func (m *mockPluginResponder) getOperationCommitCalls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.opCommitCalls
}

func (m *mockPluginResponder) getCommittedCalls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.committedCalls
}

func (m *mockPluginResponder) getRollbackCalls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.rollbackCalls
}

// newTestReloadServer creates a Server with a mock reactor and mock processes
// for testing the reload coordinator. Each pluginDef defines a mock plugin with
// its name, WantsConfigRoots, and verify/apply responses.
type pluginDef struct {
	name  string
	roots []string
	// reads are the roots of roots that the plugin reads and does not own.
	reads      []string
	configOps  []rpc.ConfigOperationDecl
	verifyResp *rpc.ConfigVerifyOutput
	applyResp  *rpc.ConfigApplyOutput
	// rollbackErr makes the plugin answer config-rollback with an error,
	// which the bridge acks CodeBroken.
	rollbackErr error
	// ignoreCommitted makes the plugin leave config-committed unanswered.
	ignoreCommitted bool
	order           *orderRecorder // optional: shared across plugins to capture cross-plugin apply order
	// trace is optional: shared across plugins to capture the order of
	// config-rollback and config-complete deliveries.
	trace *orderRecorder
	// configCompletion registers the plugin for config-complete receipts.
	configCompletion bool
	responder        *mockPluginResponder
}

func newTestReloadServer(t *testing.T, reactor *mockReloadReactor, plugins []pluginDef) *Server {
	t.Helper()

	s := &Server{
		reactor:           reactor,
		engineSubscribers: newEngineEventSubscribers(),
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	t.Cleanup(func() { s.cancel() })

	if len(plugins) == 0 {
		return s
	}

	pm := process.NewProcessManager(nil)

	for i := range plugins {
		pd := &plugins[i]

		engineEnd, pluginEnd := net.Pipe()
		t.Cleanup(func() {
			engineEnd.Close() //nolint:errcheck // test cleanup
			pluginEnd.Close() //nolint:errcheck // test cleanup
		})

		engineConn := ipc.NewPluginConn(engineEnd, engineEnd)
		pluginConn := ipc.NewPluginConn(pluginEnd, pluginEnd)

		proc := process.NewProcess(plugin.PluginConfig{Name: pd.name})
		proc.SetIndex(i)
		proc.SetRegistration(&plugin.PluginRegistration{
			WantsConfigRoots: pd.roots,
			ConfigReads:      pd.reads,
			ConfigOperations: pd.configOps,
			ConfigCompletion: pd.configCompletion,
		})
		proc.SetCapabilities(&plugin.PluginCapabilities{})
		proc.SetConn(engineConn)
		proc.SetRunning(true)

		require.NoError(t, pm.Add(pd.name, proc))

		// Start mock plugin responder
		resp := &mockPluginResponder{
			pluginConn:      pluginConn,
			pluginName:      pd.name,
			verifyResp:      pd.verifyResp,
			applyResp:       pd.applyResp,
			rollbackErr:     pd.rollbackErr,
			ignoreCommitted: pd.ignoreCommitted,
			order:           pd.order,
			trace:           pd.trace,
		}
		resp.start(s.ctx)
		pd.responder = resp
	}

	s.procManager.Store(pm)

	return s
}

// TestReloadConfigNoChange verifies that identical config produces no RPCs.
//
// VALIDATES: Empty diff → no verify/apply sent, no error returned.
// PREVENTS: Unnecessary plugin RPCs on no-op reload.
func TestReloadConfigNoChange(t *testing.T) {
	t.Parallel()

	tree := map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}
	reactor := &mockReloadReactor{tree: tree}

	plugins := []pluginDef{
		{name: "rib", roots: []string{"bgp"}},
	}
	s := newTestReloadServer(t, reactor, plugins)

	// Reload with same tree — should be a no-op.
	err := s.ReloadConfig(context.Background(), tree)
	require.NoError(t, err)

	// No RPCs should have been sent.
	require.Never(t, func() bool {
		return plugins[0].responder.getVerifyCalls() > 0 || plugins[0].responder.getApplyCalls() > 0
	}, 200*time.Millisecond, 10*time.Millisecond, "no RPCs should be sent for unchanged config")
	assert.Equal(t, 0, plugins[0].responder.getVerifyCalls())
	assert.Equal(t, 0, plugins[0].responder.getApplyCalls())

	// SetConfigTree should NOT have been called (no changes).
	reactor.mu.Lock()
	assert.Nil(t, reactor.setTree)
	reactor.mu.Unlock()
}

// TestReloadConfigAutoLoadDependencyFailureFailsClosed verifies a reload that
// adds a config section owned by an auto-loaded plugin aborts when dependency
// resolution fails.
//
// VALIDATES: Reload-time config-path plugin auto-load is fail-closed.
// PREVENTS: New config becoming running config without the plugin that owns it.
func TestReloadConfigAutoLoadDependencyFailureFailsClosed(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	require.NoError(t, registry.Register(registry.Registration{
		Name:         "auto-load-owner",
		Description:  "test auto-load owner",
		ConfigRoots:  []string{"autopath"},
		Dependencies: []string{"missing-dep"},
		RunEngine:    func(net.Conn) int { return 0 },
		CLIHandler:   func([]string) int { return 0 },
	}))

	reactor := &mockReloadReactor{tree: map[string]any{}}
	s := newTestReloadServer(t, reactor, nil)
	newTree := map[string]any{"autopath": map[string]any{"enabled": "true"}}

	err := s.ReloadConfig(context.Background(), newTree)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "config-path auto-load")
	assert.Contains(t, err.Error(), "missing-dep")
	assert.Nil(t, reactor.setTree, "failed auto-load must not update running config")
}

// TestReloadFailureStopsAutoLoadedPluginByName verifies failed reload cleanup
// uses plugin names returned by auto-load, not config roots.
//
// VALIDATES: AC-4, failed reload stops fib-kernel even though its config root is fib/kernel.
// PREVENTS: Rejected config reloads leaving auto-loaded plugin processes running.
func TestReloadFailureStopsAutoLoadedPluginByName(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const pluginName = "fib-kernel"
	require.NoError(t, registry.Register(registry.Registration{
		Name:        pluginName,
		Description: "test fib kernel owner",
		ConfigRoots: []string{"fib/kernel"},
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(pluginName, conn)
			// Only reload-rejector may refuse this reload: without an apply
			// form this plugin refuses at config-verify too, and whichever
			// refusal answers first is the one the reload reports.
			p.DeclareAppliesNothing("test fib/kernel owner: holds no config a reload applies")
			err := p.Run(context.Background(), &sdk.Registration{WantsConfig: []string{"fib/kernel"}})
			if err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))

	reactor := &mockReloadReactor{tree: map[string]any{"other": map[string]any{"enabled": false}}}
	serverCtx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s, err := NewServer(&ServerConfig{}, reactor)
	require.NoError(t, err)
	s.ctx, s.cancel = context.WithCancel(serverCtx)
	t.Cleanup(s.cancel)

	pm := process.NewProcessManager(nil)
	require.NoError(t, pm.StartWithContext(s.ctx))
	engineEnd, pluginEnd := net.Pipe()
	t.Cleanup(func() {
		engineEnd.Close() //nolint:errcheck // test cleanup
		pluginEnd.Close() //nolint:errcheck // test cleanup
	})
	rejector := process.NewProcess(plugin.PluginConfig{Name: "reload-rejector"})
	rejector.SetRegistration(&plugin.PluginRegistration{WantsConfigRoots: []string{"other"}})
	rejector.SetConn(ipc.NewPluginConn(engineEnd, engineEnd))
	rejector.SetRunning(true)
	require.NoError(t, pm.Add("reload-rejector", rejector))
	(&mockPluginResponder{
		pluginConn: ipc.NewPluginConn(pluginEnd, pluginEnd),
		pluginName: "reload-rejector",
		verifyResp: &rpc.ConfigVerifyOutput{Status: plugin.StatusError, Error: "reject other"},
	}).start(s.ctx)
	s.procManager.Store(pm)

	spawner := &lifecycleTestSpawner{ctx: s.ctx, pm: pm}
	s.SetProcessSpawner(spawner)

	newTree := map[string]any{
		"fib":   map[string]any{"kernel": map[string]any{"enabled": true}},
		"other": map[string]any{"enabled": true},
	}
	err = s.ReloadConfig(context.Background(), newTree)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "reject other")
	require.NotNil(t, spawner.pm)
	assert.Nil(t, spawner.pm.Get(pluginName), "failed reload must stop auto-loaded plugin by plugin name")
	assert.Nil(t, reactor.setTree, "failed reload must not update running config")
}

// TestReloadFailureKeepsPreExistingDependency verifies failed reload cleanup
// restores only processes started by that reload.
//
// VALIDATES: AC-4 (reload) and AC-2 (spec-plugin-restart-bounded-and-configuration-true),
// dependencies that predate a rejected reload remain running after background
// removal recovery settles.
// PREVENTS: failed auto-load rollback stopping an unrelated pre-existing dependency.
func TestReloadFailureKeepsPreExistingDependency(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const depName = "reload-existing-dependency"
	const pluginName = "reload-dependent-owner"
	require.NoError(t, registry.Register(registry.Registration{
		Name:        depName,
		Description: "pre-existing dependency",
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(depName, conn)
			if err := p.Run(context.Background(), &sdk.Registration{}); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))
	require.NoError(t, registry.Register(registry.Registration{
		Name:         pluginName,
		Description:  "test config owner with dependency",
		ConfigRoots:  []string{"fib/kernel"},
		Dependencies: []string{depName},
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(pluginName, conn)
			// Only reload-rejector may refuse this reload: without an apply
			// form this plugin refuses at config-verify too, and whichever
			// refusal answers first is the one the reload reports.
			p.DeclareAppliesNothing("test fib/kernel owner: holds no config a reload applies")
			err := p.Run(context.Background(), &sdk.Registration{WantsConfig: []string{"fib/kernel"}})
			if err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))

	reactor := &mockReloadReactor{tree: map[string]any{"other": map[string]any{"enabled": false}}}
	serverCtx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s, err := NewServer(&ServerConfig{}, reactor)
	require.NoError(t, err)
	s.ctx, s.cancel = context.WithCancel(serverCtx)
	t.Cleanup(s.cancel)

	pm := process.NewProcessManager(nil)
	require.NoError(t, pm.StartWithContext(s.ctx))
	depProc := process.NewProcess(plugin.PluginConfig{Name: depName})
	depProc.SetRunning(true)
	require.NoError(t, pm.Add(depName, depProc))

	engineEnd, pluginEnd := net.Pipe()
	t.Cleanup(func() {
		engineEnd.Close() //nolint:errcheck // test cleanup
		pluginEnd.Close() //nolint:errcheck // test cleanup
	})
	rejector := process.NewProcess(plugin.PluginConfig{Name: "reload-rejector"})
	rejector.SetRegistration(&plugin.PluginRegistration{WantsConfigRoots: []string{"other"}})
	rejector.SetConn(ipc.NewPluginConn(engineEnd, engineEnd))
	rejector.SetRunning(true)
	require.NoError(t, pm.Add("reload-rejector", rejector))
	(&mockPluginResponder{
		pluginConn: ipc.NewPluginConn(pluginEnd, pluginEnd),
		pluginName: "reload-rejector",
		verifyResp: &rpc.ConfigVerifyOutput{Status: plugin.StatusError, Error: "reject other"},
	}).start(s.ctx)
	s.procManager.Store(pm)

	spawner := &lifecycleTestSpawner{ctx: s.ctx, pm: pm}
	s.SetProcessSpawner(spawner)

	newTree := map[string]any{
		"fib":   map[string]any{"kernel": map[string]any{"enabled": true}},
		"other": map[string]any{"enabled": true},
	}
	err = s.ReloadConfig(context.Background(), newTree)
	require.Error(t, err)
	s.wg.Wait()
	assert.Nil(t, spawner.pm.Get(pluginName), "failed reload must stop newly auto-loaded plugin")
	assert.NotNil(t, spawner.pm.Get(depName), "failed reload must keep pre-existing dependency")
}

// TestReloadFailureStopsReloadAutoLoadedDependencyOnly verifies that when a
// rejected reload auto-loads an owner together with a new dependency while
// sharing a pre-existing dependency, only the reload-started owner and new
// dependency are stopped and unconfigured, while the pre-existing dependency
// stays running. It also verifies that collectOrphanedDependencies spares a
// plugin whose recorded AutoLoadReason is not AutoLoadReasonDependency.
//
// VALIDATES: spec-plugin-restart-bounded-and-configuration-true AC-2 survivor
// and AutoLoadReason defense in depth.
// PREVENTS: rejected reload cleanup leaving reload-started dependencies
// running, or orphan detection stopping independently auto-loaded plugins.
func TestReloadFailureStopsReloadAutoLoadedDependencyOnly(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const (
		preDepName = "reload-preexisting-dep"
		newDepName = "reload-new-dep"
		ownerName  = "reload-owner-two-deps"
	)
	registerSimple := func(name string) {
		require.NoError(t, registry.Register(registry.Registration{
			Name:        name,
			Description: "dependency test plugin",
			RunEngine: func(conn net.Conn) int {
				p := sdk.NewWithConn(name, conn)
				if err := p.Run(context.Background(), &sdk.Registration{}); err != nil {
					return 1
				}
				return 0
			},
			CLIHandler: func([]string) int { return 0 },
		}))
	}
	registerSimple(preDepName)
	registerSimple(newDepName)
	require.NoError(t, registry.Register(registry.Registration{
		Name:         ownerName,
		Description:  "config owner needing pre-existing and new dependency",
		ConfigRoots:  []string{"fib/kernel"},
		Dependencies: []string{preDepName, newDepName},
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(ownerName, conn)
			p.DeclareAppliesNothing("test owner: holds no config a reload applies")
			if err := p.Run(context.Background(), &sdk.Registration{WantsConfig: []string{"fib/kernel"}}); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))

	reactor := &mockReloadReactor{tree: map[string]any{"other": map[string]any{"enabled": false}}}
	serverCtx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s, err := NewServer(&ServerConfig{}, reactor)
	require.NoError(t, err)
	s.ctx, s.cancel = context.WithCancel(serverCtx)
	t.Cleanup(s.cancel)

	pm := process.NewProcessManager(nil)
	require.NoError(t, pm.StartWithContext(s.ctx))
	preDepProc := process.NewProcess(plugin.PluginConfig{Name: preDepName})
	preDepProc.SetRunning(true)
	require.NoError(t, pm.Add(preDepName, preDepProc))

	engineEnd, pluginEnd := net.Pipe()
	t.Cleanup(func() {
		engineEnd.Close() //nolint:errcheck // test cleanup
		pluginEnd.Close() //nolint:errcheck // test cleanup
	})
	rejector := process.NewProcess(plugin.PluginConfig{Name: "reload-rejector"})
	rejector.SetRegistration(&plugin.PluginRegistration{WantsConfigRoots: []string{"other"}})
	rejector.SetConn(ipc.NewPluginConn(engineEnd, engineEnd))
	rejector.SetRunning(true)
	require.NoError(t, pm.Add("reload-rejector", rejector))
	(&mockPluginResponder{
		pluginConn: ipc.NewPluginConn(pluginEnd, pluginEnd),
		pluginName: "reload-rejector",
		verifyResp: &rpc.ConfigVerifyOutput{Status: plugin.StatusError, Error: "reject other"},
	}).start(s.ctx)
	s.procManager.Store(pm)

	spawner := &lifecycleTestSpawner{ctx: s.ctx, pm: pm}
	s.SetProcessSpawner(spawner)

	newTree := map[string]any{
		"fib":   map[string]any{"kernel": map[string]any{"enabled": true}},
		"other": map[string]any{"enabled": true},
	}
	err = s.ReloadConfig(context.Background(), newTree)
	require.Error(t, err)
	s.wg.Wait()

	assert.Nil(t, spawner.pm.Get(ownerName), "rejected reload must stop reload-started owner")
	assert.Nil(t, spawner.pm.Get(newDepName), "rejected reload must stop dependency auto-loaded by that reload")
	assert.NotContains(t, spawner.pm.ConfiguredNames(), ownerName)
	assert.NotContains(t, spawner.pm.ConfiguredNames(), newDepName)
	_, ownerDown := spawner.pm.StopOf(ownerName)
	assert.False(t, ownerDown)
	_, newDepDown := spawner.pm.StopOf(newDepName)
	assert.False(t, newDepDown)
	assert.NotNil(t, spawner.pm.Get(preDepName), "rejected reload must keep pre-existing dependency running")

	// Defense in depth: collectOrphanedDependencies spares a candidate whose
	// AutoLoadReason is not AutoLoadReasonDependency.
	depOnlyProc := process.NewProcess(plugin.PluginConfig{Name: newDepName})
	depOnlyProc.SetRunning(true)
	require.NoError(t, pm.Add(newDepName, depOnlyProc))
	s.recordAutoLoadReasons([]AutoLoadedEndpoint{
		{
			Config: plugin.PluginConfig{Name: preDepName, Internal: true, Encoder: encoderJSON},
			Reason: AutoLoadReason{Kind: AutoLoadReasonConfigPath, Source: "pre-root"},
		},
		{
			Config: plugin.PluginConfig{Name: newDepName, Internal: true, Encoder: encoderJSON},
			Reason: AutoLoadReason{Kind: AutoLoadReasonDependency, Source: ownerName},
		},
	})
	orphans := s.collectOrphanedDependencies(pm, map[string]bool{ownerName: true})
	assert.True(t, orphans[newDepName], "dependency-only auto-load must be collected as orphan")
	assert.False(t, orphans[preDepName], "non-dependency AutoLoadReason must be spared by collectOrphanedDependencies")
}

// TestReloadConfigVerifyFails verifies that verify error aborts apply.
//
// VALIDATES: Verify error → no apply sent, error returned, running config unchanged.
// PREVENTS: Partial config application when a plugin rejects.
func TestReloadConfigVerifyFails(t *testing.T) {
	t.Parallel()

	oldTree := map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}
	newTree := map[string]any{"bgp": map[string]any{"router-id": "5.6.7.8"}}
	reactor := &mockReloadReactor{tree: oldTree}

	plugins := []pluginDef{
		{
			name:       "rib",
			roots:      []string{"bgp"},
			verifyResp: &rpc.ConfigVerifyOutput{Status: plugin.StatusError, Error: "invalid router-id"},
		},
	}
	s := newTestReloadServer(t, reactor, plugins)

	err := s.ReloadConfig(context.Background(), newTree)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "config verify failed")
	assert.Contains(t, err.Error(), "invalid router-id")

	// Apply should NOT have been called.
	require.Eventually(t, func() bool { return plugins[0].responder.getVerifyCalls() == 1 }, 2*time.Second, 10*time.Millisecond, "verify should have been called once")
	assert.Equal(t, 0, plugins[0].responder.getApplyCalls())

	// Running config should NOT be updated.
	reactor.mu.Lock()
	assert.Nil(t, reactor.setTree)
	reactor.mu.Unlock()
}

// TestReloadConfigVerifyThenApply verifies the happy path: verify OK → apply.
//
// VALIDATES: All verify pass → apply sent to all, running config updated.
// PREVENTS: Apply not being sent after successful verify.
func TestReloadConfigVerifyThenApply(t *testing.T) {
	t.Parallel()

	oldTree := map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}
	newTree := map[string]any{"bgp": map[string]any{"router-id": "5.6.7.8"}}
	reactor := &mockReloadReactor{tree: oldTree}

	plugins := []pluginDef{
		{name: "rib", roots: []string{"bgp"}},
	}
	s := newTestReloadServer(t, reactor, plugins)

	err := s.ReloadConfig(context.Background(), newTree)
	require.NoError(t, err)

	// Both verify and apply should have been called.
	require.Eventually(t, func() bool { return plugins[0].responder.getVerifyCalls() == 1 }, 2*time.Second, 10*time.Millisecond, "verify should have been called once")
	require.Eventually(t, func() bool { return plugins[0].responder.getApplyCalls() == 1 }, 2*time.Second, 10*time.Millisecond, "apply should have been called once")

	// Running config should be updated.
	reactor.mu.Lock()
	require.NotNil(t, reactor.setTree)
	bgpSection, ok := reactor.setTree["bgp"].(map[string]any)
	require.True(t, ok, "bgp section should be a map")
	assert.Equal(t, "5.6.7.8", bgpSection["router-id"])
	assert.Equal(t, newTree, reactor.verifyTree)
	assert.Equal(t, newTree, reactor.applyTree)
	reactor.mu.Unlock()
}

// TestReloadConfigPerRootFiltering verifies that only plugins with matching roots get RPCs.
//
// VALIDATES: Plugin only gets verify/apply for roots it declared in WantsConfigRoots.
// PREVENTS: Sending config changes to plugins that don't care about those roots.
func TestReloadConfigPerRootFiltering(t *testing.T) {
	t.Parallel()

	oldTree := map[string]any{
		"bgp":         map[string]any{"router-id": "1.2.3.4"},
		"environment": map[string]any{"log": "info"},
	}
	newTree := map[string]any{
		"bgp":         map[string]any{"router-id": "1.2.3.4"}, // Unchanged
		"environment": map[string]any{"log": "debug"},         // Changed
	}
	reactor := &mockReloadReactor{tree: oldTree}

	plugins := []pluginDef{
		{name: "bgp-plugin", roots: []string{"bgp"}},         // Only cares about bgp
		{name: "env-plugin", roots: []string{"environment"}}, // Only cares about environment
	}
	s := newTestReloadServer(t, reactor, plugins)

	err := s.ReloadConfig(context.Background(), newTree)
	require.NoError(t, err)

	// env-plugin SHOULD be called (environment changed).
	require.Eventually(t, func() bool { return plugins[1].responder.getVerifyCalls() == 1 }, 2*time.Second, 10*time.Millisecond, "env-plugin should get verify")
	require.Eventually(t, func() bool { return plugins[1].responder.getApplyCalls() == 1 }, 2*time.Second, 10*time.Millisecond, "env-plugin should get apply")

	// bgp-plugin should NOT be called (bgp unchanged).
	assert.Equal(t, 0, plugins[0].responder.getVerifyCalls(), "bgp-plugin should not get verify")
	assert.Equal(t, 0, plugins[0].responder.getApplyCalls(), "bgp-plugin should not get apply")
}

// TestReloadConfigMultiplePlugins verifies that one plugin rejecting aborts all.
//
// VALIDATES: Two plugins, one rejects verify → neither gets apply, error returned.
// PREVENTS: Apply reaching any plugin when one rejects during verify.
func TestReloadConfigMultiplePlugins(t *testing.T) {
	t.Parallel()

	oldTree := map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}
	newTree := map[string]any{"bgp": map[string]any{"router-id": "5.6.7.8"}}
	reactor := &mockReloadReactor{tree: oldTree}

	plugins := []pluginDef{
		{name: "rib", roots: []string{"bgp"}}, // Will accept
		{
			name:       "gr",
			roots:      []string{"bgp"},
			verifyResp: &rpc.ConfigVerifyOutput{Status: plugin.StatusError, Error: "GR in progress"},
		},
	}
	s := newTestReloadServer(t, reactor, plugins)

	err := s.ReloadConfig(context.Background(), newTree)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "config verify failed")
	assert.Contains(t, err.Error(), "GR in progress")

	// Neither should get apply (one rejected).
	require.Never(t, func() bool {
		return plugins[0].responder.getApplyCalls() > 0 || plugins[1].responder.getApplyCalls() > 0
	}, 200*time.Millisecond, 10*time.Millisecond, "no apply RPCs should be sent when verify fails")
	assert.Equal(t, 0, plugins[0].responder.getApplyCalls(), "bgp rib should not get apply")
	assert.Equal(t, 0, plugins[1].responder.getApplyCalls(), "gr should not get apply")

	// Running config should NOT be updated.
	reactor.mu.Lock()
	assert.Nil(t, reactor.setTree)
	reactor.mu.Unlock()
}

// TestReloadConfigConcurrentRejected verifies that concurrent reloads are rejected.
//
// VALIDATES: Second reload while first in progress → error returned.
// PREVENTS: Race conditions from concurrent config modifications.
func TestReloadConfigConcurrentRejected(t *testing.T) {
	t.Parallel()

	oldTree := map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}
	newTree := map[string]any{"bgp": map[string]any{"router-id": "5.6.7.8"}}
	reactor := &mockReloadReactor{tree: oldTree}

	// No plugins — just test the mutex.
	s := newTestReloadServer(t, reactor, nil)

	// Acquire the transaction lock to simulate an in-progress reload.
	s.reload.tryAcquire()

	// Attempt second reload — should fail immediately.
	err := s.ReloadConfig(context.Background(), newTree)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already in progress")

	// Release so cleanup works.
	s.reload.release()
}

// TestConfigTransactionDone verifies the channel a queued SIGHUP reload waits
// on: nil with the lock free, open while a transaction holds it, and closed
// when the holder releases it.
//
// VALIDATES: a queued SIGHUP reload can observe the end of the holder.
// PREVENTS: a queued SIGHUP reload waiting on an event the holder never sends.
func TestConfigTransactionDone(t *testing.T) {
	t.Parallel()

	s := newTestReloadServer(t, &mockReloadReactor{tree: map[string]any{}}, nil)

	if s.ConfigTransactionDone() != nil {
		t.Fatal("ConfigTransactionDone is not nil with the lock free")
	}
	if !s.reload.tryAcquire() {
		t.Fatal("first acquire failed")
	}
	if s.reload.tryAcquire() {
		t.Fatal("second acquire should fail while locked")
	}

	done := s.ConfigTransactionDone()
	if done == nil {
		t.Fatal("ConfigTransactionDone is nil while a transaction holds the lock")
	}
	select {
	case <-done:
		t.Fatal("ConfigTransactionDone closed before the holder released the lock")
	default:
	}

	s.reload.release()
	select {
	case <-done:
	default:
		t.Fatal("ConfigTransactionDone did not close when the holder released the lock")
	}
	if s.ConfigTransactionDone() != nil {
		t.Fatal("ConfigTransactionDone is not nil after release")
	}

	if !s.reload.tryAcquire() {
		t.Fatal("acquire after release failed")
	}
	s.reload.release()
}

// TestReloadFromDiskParseError verifies that config parse errors are propagated.
//
// VALIDATES: Config parse failure → error returned, running config unchanged.
// PREVENTS: Corrupt config being applied after parse failure.
func TestReloadFromDiskParseError(t *testing.T) {
	t.Parallel()

	oldTree := map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}
	reactor := &mockReloadReactor{tree: oldTree}
	s := newTestReloadServer(t, reactor, nil)

	// Set a failing config loader.
	s.SetConfigLoader(func() (map[string]any, []plugin.PluginConfig, error) {
		return nil, nil, fmt.Errorf("syntax error at line 42")
	})

	err := s.ReloadFromDisk(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "config parse error")
	assert.Contains(t, err.Error(), "syntax error at line 42")

	// Running config should NOT be updated.
	reactor.mu.Lock()
	assert.Nil(t, reactor.setTree)
	reactor.mu.Unlock()
}

// TestReloadFromDiskNoLoader verifies error when no loader is configured.
//
// VALIDATES: Missing loader → clear error.
// PREVENTS: Nil pointer dereference on missing loader.
func TestReloadFromDiskNoLoader(t *testing.T) {
	t.Parallel()

	reactor := &mockReloadReactor{tree: map[string]any{}}
	s := newTestReloadServer(t, reactor, nil)

	err := s.ReloadFromDisk(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no config loader")
}

// TestHasConfigLoader verifies the HasConfigLoader predicate.
//
// VALIDATES: Returns false before SetConfigLoader, true after.
// PREVENTS: SIGHUP handler taking coordinator path when no loader is configured.
func TestHasConfigLoader(t *testing.T) {
	t.Parallel()

	reactor := &mockReloadReactor{tree: map[string]any{}}
	s := newTestReloadServer(t, reactor, nil)

	assert.False(t, s.HasConfigLoader(), "should be false before SetConfigLoader")

	s.SetConfigLoader(func() (map[string]any, []plugin.PluginConfig, error) {
		return map[string]any{}, nil, nil
	})

	assert.True(t, s.HasConfigLoader(), "should be true after SetConfigLoader")
}

// TestDiffMapsLocal removed — the private server-local map-diff helper it
// exercised is deleted; the surviving canonical config.DiffMaps is covered by the 12
// tests in internal/component/config/diff_test.go (spec-unify-config-diff, R-2).

// TestRootHasChanges verifies root matching for diff filtering.
//
// VALIDATES: rootHasChanges correctly matches config paths to roots.
// PREVENTS: Plugins getting RPCs for roots they didn't register.
func TestRootHasChanges(t *testing.T) {
	t.Parallel()

	diff := &config.ConfigDiff{
		Added:   map[string]any{"bgp/peer/p2": "added"},
		Removed: map[string]any{"environment": "removed"},
		Changed: map[string]config.DiffPair{"bgp/router-id": {Old: "old", New: "new"}},
	}

	assert.True(t, rootHasChanges(diff, "bgp"))
	assert.True(t, rootHasChanges(diff, "environment"))
	assert.False(t, rootHasChanges(diff, "plugin"))
	assert.True(t, rootHasChanges(diff, "*"))
}

// TestRootHasChangesUnderAnAddedOrRemovedAncestor pins that a nested root counts
// as changed when the diff records it only through an ancestor key.
//
// VALIDATES: config.DiffMaps records a wholly added or removed subtree as ONE
// key ("traffic", "ddos"), and a plugin declaring a nested root under it
// ("traffic/usage", "ddos/local") still counts as changed, but only when the
// ancestor's value actually holds that root.
// PREVENTS: a live commit that adds `traffic { usage { ... } }` auto-loading
// traffic-usage and then sending it no verify and no apply, and deleting the
// whole `ddos` block stopping ddos-local without telling it.
func TestRootHasChangesUnderAnAddedOrRemovedAncestor(t *testing.T) {
	t.Parallel()

	diff := &config.ConfigDiff{
		Added:   map[string]any{"traffic": map[string]any{"usage": map[string]any{"interface": "lo"}}},
		Removed: map[string]any{"ddos": map[string]any{"local": map[string]any{}}},
		Changed: map[string]config.DiffPair{
			"anomaly": {Old: "flat", New: map[string]any{"shape": map[string]any{}}},
		},
	}
	assert.True(t, rootHasChanges(diff, "traffic/usage"), "added ancestor holding the root")
	assert.True(t, rootHasChanges(diff, "ddos/local"), "removed ancestor holding the root")
	assert.True(t, rootHasChanges(diff, "anomaly/shape"), "changed ancestor whose new value holds the root")
	assert.False(t, rootHasChanges(diff, "traffic/shaping"), "added ancestor NOT holding the root")
	assert.False(t, rootHasChanges(diff, "ddos/detect"), "removed ancestor NOT holding the root")
	assert.False(t, rootHasChanges(diff, "anomaly/detect"), "changed ancestor NOT holding the root")
	assert.False(t, rootHasChanges(diff, "trafficx/usage"), "segment boundary")
}

// TestBuildDiffSectionsFilesAnAncestorKeyUnderItsDeclaredRoot pins that the
// subtree a nested root holds inside a wholly added or removed ancestor reaches
// the section keyed by that declared root.
//
// VALIDATES: an Added "traffic" key gives declared root "traffic/usage" a
// section whose Added holds "traffic/usage" with the usage subtree; a Removed
// "ddos" key gives "ddos/local" a section whose Removed holds "ddos/local"; the
// ancestor key itself stays filed under its own root.
// PREVENTS: the orchestrator's exact lookup (filterDiffs) missing the nested
// root, so runVerify and runApply skip the plugin even after rootHasChanges put
// it among the affected.
func TestBuildDiffSectionsFilesAnAncestorKeyUnderItsDeclaredRoot(t *testing.T) {
	t.Parallel()

	diff := &config.ConfigDiff{
		Added:   map[string]any{"traffic": map[string]any{"usage": map[string]any{"interface": "lo"}}},
		Removed: map[string]any{"ddos": map[string]any{"local": map[string]any{"enabled": "true"}}},
	}
	sectionMap := make(map[string]rpc.ConfigDiffSection)
	for _, s := range buildDiffSections(diff, []string{"traffic/usage", "ddos/local", "ddos/detect"}) {
		sectionMap[s.Root] = s
	}

	sec, ok := sectionMap["traffic/usage"]
	require.True(t, ok, "traffic/usage must get a section, or the orchestrator never drives the plugin")
	var addedData map[string]any
	require.NoError(t, json.Unmarshal([]byte(sec.Added), &addedData))
	assert.Equal(t, map[string]any{"traffic/usage": map[string]any{"interface": "lo"}}, addedData)

	sec, ok = sectionMap["ddos/local"]
	require.True(t, ok, "ddos/local must get a section when its parent block is deleted")
	var removedData map[string]any
	require.NoError(t, json.Unmarshal([]byte(sec.Removed), &removedData))
	assert.Equal(t, map[string]any{"ddos/local": map[string]any{"enabled": "true"}}, removedData)

	_, ok = sectionMap["ddos/detect"]
	assert.False(t, ok, "the removed ancestor held no detect subtree")

	top, ok := sectionMap["traffic"]
	require.True(t, ok, "the ancestor key stays under its own root")
	var topData map[string]any
	require.NoError(t, json.Unmarshal([]byte(top.Added), &topData))
	assert.Contains(t, topData, "traffic")
}

// TestBuildDiffSectionsFilesAChangedAncestorUnderItsDeclaredRoot pins the
// Changed arm of the declared-root pass: an ancestor key whose value changed
// gives the declared root an add, a removal or a change, by which side holds it.
//
// VALIDATES: "traffic" changed from a scalar to a map holding usage gives
// "traffic/usage" an Added entry; "ddos" changed from a map holding local to a
// scalar gives "ddos/local" a Removed entry; "anomaly" holding detect on both
// sides gives "anomaly/detect" a Changed pair of the two subtrees.
// PREVENTS: a type change at an ancestor reaching no section for the nested
// root, so the orchestrator skips the plugin whose subtree appeared or vanished.
func TestBuildDiffSectionsFilesAChangedAncestorUnderItsDeclaredRoot(t *testing.T) {
	t.Parallel()

	diff := &config.ConfigDiff{
		Changed: map[string]config.DiffPair{
			"traffic": {Old: "x", New: map[string]any{"usage": map[string]any{"interface": "lo"}}},
			"ddos":    {Old: map[string]any{"local": map[string]any{"enabled": "true"}}, New: "x"},
			"anomaly": {
				Old: map[string]any{"detect": map[string]any{"floor": "1"}},
				New: map[string]any{"detect": map[string]any{"floor": "2"}},
			},
		},
	}
	sectionMap := make(map[string]rpc.ConfigDiffSection)
	for _, s := range buildDiffSections(diff, []string{"traffic/usage", "ddos/local", "anomaly/detect"}) {
		sectionMap[s.Root] = s
	}

	usage, ok := sectionMap["traffic/usage"]
	require.True(t, ok)
	var added map[string]any
	require.NoError(t, json.Unmarshal([]byte(usage.Added), &added))
	assert.Equal(t, map[string]any{"traffic/usage": map[string]any{"interface": "lo"}}, added)
	assert.Empty(t, usage.Removed)
	assert.Empty(t, usage.Changed)

	local, ok := sectionMap["ddos/local"]
	require.True(t, ok)
	var removed map[string]any
	require.NoError(t, json.Unmarshal([]byte(local.Removed), &removed))
	assert.Equal(t, map[string]any{"ddos/local": map[string]any{"enabled": "true"}}, removed)
	assert.Empty(t, local.Added)
	assert.Empty(t, local.Changed)

	detect, ok := sectionMap["anomaly/detect"]
	require.True(t, ok)
	var changed map[string]config.DiffPair
	require.NoError(t, json.Unmarshal([]byte(detect.Changed), &changed))
	assert.Equal(t, map[string]config.DiffPair{"anomaly/detect": {
		Old: map[string]any{"floor": "1"},
		New: map[string]any{"floor": "2"},
	}}, changed)
	assert.Empty(t, detect.Added)
	assert.Empty(t, detect.Removed)
}

// TestReloadConfigRootRemoved verifies that removing an entire config root
// still notifies the plugin (verify + apply).
//
// VALIDATES: Plugin gets verify with empty data when its root is removed from new config.
// PREVENTS: Silent skip of plugins when their config root disappears entirely.
func TestReloadConfigRootRemoved(t *testing.T) {
	t.Parallel()

	oldTree := map[string]any{
		"bgp":         map[string]any{"router-id": "1.2.3.4"},
		"environment": map[string]any{"log": "info"},
	}
	// New config removes "bgp" entirely.
	newTree := map[string]any{
		"environment": map[string]any{"log": "info"},
	}
	reactor := &mockReloadReactor{tree: oldTree}

	plugins := []pluginDef{
		{name: "rib", roots: []string{"bgp"}},
	}
	s := newTestReloadServer(t, reactor, plugins)

	err := s.ReloadConfig(context.Background(), newTree)
	require.NoError(t, err)

	// Plugin MUST get both verify and apply even though root was removed.
	require.Eventually(t, func() bool { return plugins[0].responder.getVerifyCalls() == 1 }, 2*time.Second, 10*time.Millisecond, "bgp rib should get verify for removed root")
	require.Eventually(t, func() bool { return plugins[0].responder.getApplyCalls() == 1 }, 2*time.Second, 10*time.Millisecond, "bgp rib should get apply for removed root")

	// Running config should be updated.
	reactor.mu.Lock()
	require.NotNil(t, reactor.setTree)
	_, hasBGP := reactor.setTree["bgp"]
	assert.False(t, hasBGP, "bgp should not be in new tree")
	reactor.mu.Unlock()
}

// TestReloadConfigWildcardRoot verifies that plugins with WantsConfigRoots: ["*"]
// receive apply diff sections for all roots.
//
// VALIDATES: Wildcard root receives verify and apply for any changed root.
// PREVENTS: Apply-phase filter failing to match wildcard against concrete root names.
func TestReloadConfigWildcardRoot(t *testing.T) {
	t.Parallel()

	oldTree := map[string]any{
		"bgp":         map[string]any{"router-id": "1.2.3.4"},
		"environment": map[string]any{"log": "info"},
	}
	newTree := map[string]any{
		"bgp":         map[string]any{"router-id": "5.6.7.8"},
		"environment": map[string]any{"log": "debug"},
	}
	reactor := &mockReloadReactor{tree: oldTree}

	plugins := []pluginDef{
		{name: "monitor", roots: []string{"*"}},
	}
	s := newTestReloadServer(t, reactor, plugins)

	err := s.ReloadConfig(context.Background(), newTree)
	require.NoError(t, err)

	// Wildcard plugin MUST get both verify and apply.
	require.Eventually(t, func() bool { return plugins[0].responder.getVerifyCalls() == 1 }, 2*time.Second, 10*time.Millisecond, "wildcard plugin should get verify")
	require.Eventually(t, func() bool { return plugins[0].responder.getApplyCalls() == 1 }, 2*time.Second, 10*time.Millisecond, "wildcard plugin should get apply")

	// Running config should be updated.
	reactor.mu.Lock()
	require.NotNil(t, reactor.setTree)
	reactor.mu.Unlock()
}

// TestDiffPairJSONKeys verifies that config.DiffPair marshals with kebab-case keys.
//
// VALIDATES: JSON output uses "old"/"new" not "Old"/"New".
// PREVENTS: PascalCase JSON keys violating ze JSON format standard.
func TestDiffPairJSONKeys(t *testing.T) {
	t.Parallel()

	dp := config.DiffPair{Old: "before", New: "after"}
	j, err := json.Marshal(dp)
	require.NoError(t, err)

	s := string(j)
	assert.Contains(t, s, `"old"`)
	assert.Contains(t, s, `"new"`)
	assert.NotContains(t, s, `"Old"`)
	assert.NotContains(t, s, `"New"`)
}

// TestBuildDiffSections verifies per-root grouping of diff entries.
//
// VALIDATES: Flat config keys are grouped by top-level root into ConfigDiffSections.
// PREVENTS: Diff data being sent to wrong root section.
func TestBuildDiffSections(t *testing.T) {
	t.Parallel()

	diff := &config.ConfigDiff{
		Added:   map[string]any{"bgp/peer/p2": "new-peer"},
		Removed: map[string]any{"environment/log": "info"},
		Changed: map[string]config.DiffPair{"bgp/router-id": {Old: "1.2.3.4", New: "5.6.7.8"}},
	}

	// No declared roots: grouping falls back to top-level roots, the behavior
	// this test has always pinned.
	sections := buildDiffSections(diff, nil)

	// Should have 2 sections: bgp and environment.
	require.Len(t, sections, 2)

	sectionMap := make(map[string]rpc.ConfigDiffSection)
	for _, s := range sections {
		sectionMap[s.Root] = s
	}

	bgpSection, ok := sectionMap["bgp"]
	require.True(t, ok, "should have bgp section")
	assert.NotEmpty(t, bgpSection.Added)
	assert.NotEmpty(t, bgpSection.Changed)
	assert.Empty(t, bgpSection.Removed)

	// Verify JSON content.
	var addedData map[string]any
	require.NoError(t, json.Unmarshal([]byte(bgpSection.Added), &addedData))
	assert.Equal(t, "new-peer", addedData["bgp/peer/p2"])

	envSection, ok := sectionMap["environment"]
	require.True(t, ok, "should have environment section")
	assert.NotEmpty(t, envSection.Removed)
	assert.Empty(t, envSection.Added)
	assert.Empty(t, envSection.Changed)
}

// TestBuildDiffSectionsNestedDeclaredRoot pins that a diff key is filed under the
// NESTED root its plugin declared, not that root's top-level ancestor.
//
// VALIDATES: with a declared root "ddos/local", the key
// "ddos/local/forward-mitigation" lands in a section whose Root is exactly
// "ddos/local", so the orchestrator's exact-match filterDiffs
// (internal/component/config/transaction/orchestrator.go:487-503) finds it;
// sibling keys under other ddos subtrees stay out of that section.
// PREVENTS: the SIGHUP dead-end behind test/plugin/ddos-transit-forward-drop.ci
// Phase B. Filing every key under "ddos" while the participant declared
// "ddos/local" made the lookup miss, so runVerify (:340-344) and runApply
// (:397-401) both `continue` past the plugin and the reload reported success
// having delivered nothing. All eight nested-root plugins were affected:
// ddos/{detect,local,observe,flowspec,flowtriq}, anomaly/{detect,shape},
// traffic/usage.
func TestBuildDiffSectionsNestedDeclaredRoot(t *testing.T) {
	t.Parallel()

	diff := &config.ConfigDiff{
		Changed: map[string]config.DiffPair{
			"ddos/local/forward-mitigation": {Old: "true", New: "false"},
			"ddos/detect/absolute-floor":    {Old: "1000", New: "2000"},
		},
		Added: map[string]any{"ddos/observe/incident-ring-size": "100"},
	}
	declared := []string{"ddos/local", "ddos/detect"}

	sectionMap := make(map[string]rpc.ConfigDiffSection)
	for _, s := range buildDiffSections(diff, declared) {
		sectionMap[s.Root] = s
	}

	local, ok := sectionMap["ddos/local"]
	require.True(t, ok, "a plugin declaring ddos/local must get a section keyed ddos/local, or the orchestrator never drives it")
	var changed map[string]any
	require.NoError(t, json.Unmarshal([]byte(local.Changed), &changed))
	assert.Contains(t, changed, "ddos/local/forward-mitigation")
	assert.NotContains(t, changed, "ddos/detect/absolute-floor", "sibling subtree leaked into ddos/local")

	detect, ok := sectionMap["ddos/detect"]
	require.True(t, ok, "ddos/detect was declared too and must get its own section")
	require.NoError(t, json.Unmarshal([]byte(detect.Changed), &changed))
	assert.Contains(t, changed, "ddos/detect/absolute-floor")

	// ddos/observe was NOT declared by any participant in this reload, so its key
	// keeps the top-level fallback rather than vanishing.
	observe, ok := sectionMap["ddos"]
	require.True(t, ok, "an undeclared subtree must still be filed under its top-level root")
	var added map[string]any
	require.NoError(t, json.Unmarshal([]byte(observe.Added), &added))
	assert.Contains(t, added, "ddos/observe/incident-ring-size")
}

// TestGroupRootForSegmentBoundary pins that declared-root matching respects path
// segment boundaries and prefers the longest match.
//
// VALIDATES: "ddos/localhost/x" is not claimed by declared root "ddos/local";
// an exact key match is included; both nested child and parent declared roots
// receive matching keys; an unmatched key falls back to its top-level root.
// PREVENTS: a plain strings.HasPrefix filing one plugin's keys into another
// plugin's section (ddos/local vs a hypothetical ddos/localhost), or a nested
// root starving its parent root.
func TestGroupRootForSegmentBoundary(t *testing.T) {
	t.Parallel()

	declared := []string{"ddos/local", "ddos", "*"}
	cases := []struct {
		key  string
		want []string
	}{
		{"ddos/local/forward-mitigation", []string{"ddos/local", "ddos"}},
		{"ddos/local", []string{"ddos/local", "ddos"}},
		{"ddos/localhost/x", []string{"ddos"}},
		{"ddos/detect/absolute-floor", []string{"ddos"}},
		{"traffic/usage/enabled", []string{"traffic"}},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			t.Parallel()
			got := matchingDeclaredRoots(tc.key, declared)
			assert.Equal(t, tc.want, got, "matchingDeclaredRoots(%q)", tc.key)
		})
	}
}

// VALIDATES: when both an ancestor root ("interface") and a nested child root
// ("interface/wireguard") are declared by separate participants, a diff key
// under the nested root is filed into both sections so neither participant is
// starved by FilterDiffs.
// PREVENTS: a nested-root plugin (such as firewall-wireguard declaring
// interface/wireguard) swallowing WireGuard reloads before the parent
// interface plugin sees them.
func TestBuildDiffSectionsParentAndNestedBothDeclared(t *testing.T) {
	t.Parallel()

	diff := &config.ConfigDiff{
		Changed: map[string]config.DiffPair{
			"interface/wireguard/wg0/peer/p1/allowed-ips": {
				Old: []any{"@branch"},
				New: []any{"@quarantine"},
			},
		},
	}
	sectionMap := make(map[string]rpc.ConfigDiffSection)
	for _, s := range buildDiffSections(diff, []string{"interface", "interface/wireguard"}) {
		sectionMap[s.Root] = s
	}

	for _, wantRoot := range []string{"interface", "interface/wireguard"} {
		sec, ok := sectionMap[wantRoot]
		require.True(t, ok, "declared root %q must receive its diff section", wantRoot)
		var changed map[string]any
		require.NoError(t, json.Unmarshal([]byte(sec.Changed), &changed))
		assert.Contains(t, changed, "interface/wireguard/wg0/peer/p1/allowed-ips")
	}
}

// TestReloadVerifyCrashedPlugin verifies that a crashed plugin (conn==nil)
// during verify phase causes a verify error.
//
// VALIDATES: conn==nil during verify → verify error returned with plugin name.
// PREVENTS: Silent skip of crashed plugins during verify.
func TestReloadVerifyCrashedPlugin(t *testing.T) {
	t.Parallel()

	oldTree := map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}
	newTree := map[string]any{"bgp": map[string]any{"router-id": "5.6.7.8"}}
	reactor := &mockReloadReactor{tree: oldTree}

	plugins := []pluginDef{
		{name: "crashed-plugin", roots: []string{"bgp"}},
	}
	s := newTestReloadServer(t, reactor, plugins)

	// Simulate crash: close conn so Conn() returns nil.
	proc := s.procManager.Load().Get("crashed-plugin")
	proc.CloseConnForTest()

	err := s.ReloadConfig(context.Background(), newTree)
	require.Error(t, err, "should fail when plugin conn is nil during verify")
	assert.Contains(t, err.Error(), "crashed-plugin")
	assert.Contains(t, err.Error(), "verify")

	// Running config should NOT be updated.
	reactor.mu.Lock()
	assert.Nil(t, reactor.setTree)
	reactor.mu.Unlock()
}

// TestReloadApplyErrorReturned verifies that plugin apply rejection
// is returned as an error to the caller (not swallowed).
//
// VALIDATES: Plugin apply rejection → rollback fires, running config unchanged, error returned.
// PREVENTS: Partial apply leaving the runtime in a mixed old/new state.
func TestReloadApplyErrorReturned(t *testing.T) {
	t.Parallel()

	oldTree := map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}
	newTree := map[string]any{"bgp": map[string]any{"router-id": "5.6.7.8"}}
	reactor := &mockReloadReactor{tree: oldTree}

	plugins := []pluginDef{
		{
			name:      "rib",
			roots:     []string{"bgp"},
			applyResp: &rpc.ConfigApplyOutput{Status: plugin.StatusError, Error: "apply rejected"},
		},
	}
	s := newTestReloadServer(t, reactor, plugins)

	err := s.ReloadConfig(context.Background(), newTree)
	require.Error(t, err, "should return error when plugin rejects apply")
	assert.Contains(t, err.Error(), "apply rejected")
	assert.Contains(t, err.Error(), "rib")

	// With the TxCoordinator, an apply rejection triggers rollback, so the
	// running config tree is NOT updated: the runtime goes back to the old
	// state via the rollback callbacks. This differs from the legacy reload
	// path that used to partial-apply and still call SetConfigTree.
	reactor.mu.Lock()
	assert.Nil(t, reactor.setTree, "reactor config tree should not be updated after rollback")
	reactor.mu.Unlock()
}

// TestReloadVerifyCrashedPluginMultiple verifies that when one of several plugins
// has conn==nil, the verify phase catches it and aborts reload.
//
// VALIDATES: One crashed plugin among many → verify error with crashed plugin name.
// PREVENTS: Partial verify when one plugin in a group has died.
func TestReloadVerifyCrashedPluginMultiple(t *testing.T) {
	t.Parallel()

	oldTree := map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}
	newTree := map[string]any{"bgp": map[string]any{"router-id": "5.6.7.8"}}
	reactor := &mockReloadReactor{tree: oldTree}

	// Two plugins: first responds normally, second has conn niled before reload.
	// Verify phase will see conn==nil on the second and fail.
	plugins := []pluginDef{
		{name: "healthy", roots: []string{"bgp"}},
		{name: "crashed", roots: []string{"bgp"}},
	}
	s := newTestReloadServer(t, reactor, plugins)

	// Nil conn for "crashed" before reload — verify phase catches this.
	proc := s.procManager.Load().Get("crashed")
	proc.CloseConnForTest()

	err := s.ReloadConfig(context.Background(), newTree)
	require.Error(t, err, "should fail when plugin conn is nil during verify")
	assert.Contains(t, err.Error(), "crashed")
	assert.Contains(t, err.Error(), "verify")
}

// TestReloadProcessDiedBetweenVerifyAndApply verifies that if a plugin's conn
// becomes nil after verify succeeds but before apply starts, the reload aborts.
//
// VALIDATES: Process death between verify and apply → reload aborted.
// PREVENTS: Sending apply to a subset of plugins when one has died.
func TestReloadProcessDiedBetweenVerifyAndApply(t *testing.T) {
	t.Parallel()

	oldTree := map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}
	newTree := map[string]any{"bgp": map[string]any{"router-id": "5.6.7.8"}}
	reactor := &mockReloadReactor{tree: oldTree}

	// Plugin responds to verify OK, then dies before apply.
	plugins := []pluginDef{
		{name: "dies-after-verify", roots: []string{"bgp"}},
	}
	s := newTestReloadServer(t, reactor, plugins)

	proc := s.procManager.Load().Get("dies-after-verify")

	// Use beforeVerifyRsp to deterministically nil engineConn BEFORE the verify
	// response is sent. Only nil the pointer — do NOT close the underlying connection,
	// because the coordinator's in-flight SendConfigVerify still needs to read the
	// response through the old reference. The pre-apply alive check calls Conn()
	// which returns nil, triggering the abort.
	plugins[0].responder.mu.Lock()
	plugins[0].responder.beforeVerifyRsp = func() {
		proc.ClearConnForTest()
	}
	plugins[0].responder.mu.Unlock()

	err := s.ReloadConfig(context.Background(), newTree)
	require.Error(t, err, "should fail when plugin dies between verify and apply")
	assert.Contains(t, err.Error(), "dies-after-verify")

	// Running config should NOT be updated when pre-apply check fails.
	reactor.mu.Lock()
	assert.Nil(t, reactor.setTree, "config should NOT be updated when process died between phases")
	reactor.mu.Unlock()
}

// TestReloadTxCoordinatorRollback verifies that when one plugin fails apply
// the TxCoordinator publishes rollback to every participant, the RPC bridge
// dispatches config-rollback to each plugin process, and the reactor config
// tree stays at the old state because rollback reverts the runtime.
//
// VALIDATES: Apply failure -> broadcast rollback -> every participant
// receives config-rollback -> reactor.SetConfigTree NOT called.
// PREVENTS: Apply error leaving half the plugins applied without rollback,
// which would corrupt the runtime and regress the transaction protocol.
func TestReloadTxCoordinatorRollback(t *testing.T) {
	t.Parallel()

	oldTree := map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}
	newTree := map[string]any{"bgp": map[string]any{"router-id": "5.6.7.8"}}
	reactor := &mockReloadReactor{tree: oldTree}

	plugins := []pluginDef{
		{name: "rib", roots: []string{"bgp"}},
		{
			name:      "gr",
			roots:     []string{"bgp"},
			applyResp: &rpc.ConfigApplyOutput{Status: plugin.StatusError, Error: "journal full"},
		},
	}
	s := newTestReloadServer(t, reactor, plugins)

	err := s.ReloadConfig(context.Background(), newTree)
	require.Error(t, err, "apply rejection should surface as reload error")
	assert.Contains(t, err.Error(), "journal full")
	assert.Contains(t, err.Error(), "gr")

	// Every participant gets a config-rollback RPC via the bridge because
	// the orchestrator broadcasts rollback to all participants when any
	// single apply fails. Even the plugin whose apply failed receives it;
	// its SDK runs no rollback handler for an apply it did not accept
	// (pkg/plugin/sdk/config_tx_gate.go).
	require.Eventually(t, func() bool { return plugins[0].responder.getRollbackCalls() == 1 }, 2*time.Second, 10*time.Millisecond, "bgp rib should receive rollback RPC")
	require.Eventually(t, func() bool { return plugins[1].responder.getRollbackCalls() == 1 }, 2*time.Second, 10*time.Millisecond, "gr should receive rollback RPC")

	// Config tree stays at the old state because the runtime was rolled
	// back. The legacy reload path would have called SetConfigTree; the
	// transaction protocol deliberately does not.
	reactor.mu.Lock()
	assert.Nil(t, reactor.setTree, "reactor config tree should not be updated after rollback")
	reactor.mu.Unlock()

	// A transaction that rolled back never commits.
	assert.Equal(t, 0, plugins[0].responder.getCommittedCalls(), "a rolled-back transaction must not send config-committed")
	assert.Equal(t, 0, plugins[1].responder.getCommittedCalls(), "a rolled-back transaction must not send config-committed")
}

// TestReloadRollbackOfLostRunningConfigReachesRestart follows a plugin whose
// apply lost its running config through the whole engine side of the repair:
// its rollback answers an error, the bridge acks it CodeBroken
// (dispatchRollback), the coordinator hands it to the restart function
// (handleRollbackAck, Server.restartPlugin), and the reload answer tells the
// operator the outcome after the apply failure.
//
// VALIDATES: review round 3 NOTE-5 and ISSUE-7 (b).
// PREVENTS: a broken rollback that restarts nothing, or a reload answer that
// leaves the operator guessing what the rollback left running.
// METHOD: the process manager was never started, so the restart is reached
// and fails, which the answer must say.
func TestReloadRollbackOfLostRunningConfigReachesRestart(t *testing.T) {
	t.Parallel()

	oldTree := map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}
	newTree := map[string]any{"bgp": map[string]any{"router-id": "5.6.7.8"}}
	reactor := &mockReloadReactor{tree: oldTree}

	plugins := []pluginDef{
		{name: "rib", roots: []string{"bgp"}},
		{
			name:        "gr",
			roots:       []string{"bgp"},
			applyResp:   &rpc.ConfigApplyOutput{Status: plugin.StatusError, Error: "listener 127.0.0.1:67 lost"},
			rollbackErr: errors.New("listener 127.0.0.1:67 still in use"),
		},
	}
	s := newTestReloadServer(t, reactor, plugins)
	s.SetProcessSpawner(&lifecycleTestSpawner{ctx: s.ctx, pm: s.procManager.Load()})

	err := s.ReloadConfig(context.Background(), newTree)
	require.Error(t, err)
	msg := err.Error()
	assert.Contains(t, msg, "listener 127.0.0.1:67 lost", "the apply failure comes first")
	assert.Contains(t, msg, "Rollback: gr could not put its running config back")
	assert.Contains(t, msg, "listener 127.0.0.1:67 still in use")
	assert.Contains(t, msg, "ze refused to restart it", "the restart function was reached and its refusal reported")
	assert.Contains(t, msg, "process manager not started")
	assert.NotContains(t, msg, "rib could not", "rib put its running config back")
}

// TestReloadTxCoordinatorCommitted verifies that a transaction which commits
// tells every participant so, through the bridge's config-committed RPC.
//
// VALIDATES: all applies succeed -> (config, committed) -> each participant
// receives config-committed once, before ReloadConfig returns.
// PREVENTS: a plugin never learning that its apply is permanent, so a later
// transaction's broadcast rollback replays the committed apply's undo and
// restores the state from two commits back (journal row
// rollback-forgets-partial-apply).
func TestReloadTxCoordinatorCommitted(t *testing.T) {
	t.Parallel()

	oldTree := map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}
	newTree := map[string]any{"bgp": map[string]any{"router-id": "5.6.7.8"}}
	reactor := &mockReloadReactor{tree: oldTree}

	plugins := []pluginDef{
		{name: "rib", roots: []string{"bgp"}},
		{name: "gr", roots: []string{"bgp"}},
	}
	s := newTestReloadServer(t, reactor, plugins)

	require.NoError(t, s.ReloadConfig(context.Background(), newTree))

	// The committed event is dispatched synchronously inside the
	// transaction, so the RPCs have completed by the time ReloadConfig
	// returns: no wait is needed, and a later arrival would be a defect.
	assert.Equal(t, 1, plugins[0].responder.getCommittedCalls(), "rib should receive config-committed")
	assert.Equal(t, 1, plugins[1].responder.getCommittedCalls(), "gr should receive config-committed")
	assert.Equal(t, 0, plugins[0].responder.getRollbackCalls(), "a committed transaction must not roll back")
}

// TestReloadTxVerifyReceivesFullSubtree verifies that plugins see the
// post-change candidate subtree for their declared root when the
// TxCoordinator drives verify, matching the legacy reload.go contract.
//
// VALIDATES: ConfigSection.Data handed to OnConfigVerify is the full
// subtree JSON (e.g. {"router-id":"5.6.7.8"}) and not the diff shape
// ({"bgp/router-id":{"old":...,"new":...}}).
// PREVENTS: Plugins validating against a malformed diff payload instead
// of the candidate config -- a subtle regression that mock tests
// without payload inspection would miss.
func TestReloadTxVerifyReceivesFullSubtree(t *testing.T) {
	t.Parallel()

	oldTree := map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}
	newTree := map[string]any{"bgp": map[string]any{"router-id": "5.6.7.8"}}
	reactor := &mockReloadReactor{tree: oldTree}

	plugins := []pluginDef{
		{name: "rib", roots: []string{"bgp"}},
	}
	s := newTestReloadServer(t, reactor, plugins)

	err := s.ReloadConfig(context.Background(), newTree)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return plugins[0].responder.getVerifyCalls() == 1 }, 2*time.Second, 10*time.Millisecond)

	plugins[0].responder.mu.Lock()
	sections := append([]rpc.ConfigSection(nil), plugins[0].responder.verifySections...)
	plugins[0].responder.mu.Unlock()

	require.Len(t, sections, 1, "plugin should receive exactly one section for the bgp root")
	assert.Equal(t, "bgp", sections[0].Root)

	var data map[string]any
	require.NoError(t, json.Unmarshal([]byte(sections[0].Data), &data))
	bgp, ok := data["bgp"].(map[string]any)
	require.True(t, ok, "ExtractConfigSubtree wraps the leaf in its path, so the Data JSON starts with the root key; got %v", data)
	assert.Equal(t, "5.6.7.8", bgp["router-id"], "plugin should see the post-change candidate subtree")
	// Diff-shaped encoding would surface keys like "bgp/router-id" at the
	// top level (the mistake fixed here). Assert that neither shape leaks
	// through so a future regression is caught immediately.
	assert.NotContains(t, data, "bgp/router-id", "plugin must not see diff-shaped keys at top level")
	assert.NotContains(t, bgp, "old", "plugin must not see DiffPair fields")
	assert.NotContains(t, bgp, "new", "plugin must not see DiffPair fields")
}

// TestReloadTxAppliesCoarseSectionsBeforeBinderStarts verifies that the
// participants which apply a whole section on one root are applied BEFORE the
// decomposed operation that starts what that root binds.
//
// It replaces TestReloadTxApplyBGPLast, which asserted the same ordering by
// checking that the participant literally named "bgp" came last. That sort is
// deleted: the position comes from the operation graph now, which places every
// coarse section-apply node after the addresses a commit adds and before the
// first create or modify that binds them (placeSectionNodes in
// internal/component/config/transaction/solver.go). So the ordering holds for
// any root with any name, and the three participants below register in an
// order that would defeat a name check and a slice sort alike.
//
// The commit also ADDS addressing the binder start does not consume, which is
// the case a version of this test without any could not see. The two
// operations are then free of each other, the decomposer hands the binder
// start over first, and the coarse nodes are placed after the last addressing
// addition: the binder start ran ahead of every section until the solver took
// the requirement's phases as its order (operationPhase in
// internal/component/config/transaction/solver.go).
//
// VALIDATES: phase 5 of the requirement. A binder starts after the plugins
// that configure the subsystems it uses have applied their sections, and after
// the addressing of the same commit.
// PREVENTS: a peer coming up against an unconfigured RIB, which is what the
// deleted name sort was standing in for, and which a coarse node placed after
// the peer operation reintroduces.
func TestReloadTxAppliesCoarseSectionsBeforeBinderStarts(t *testing.T) {
	savedOperations := transaction.SnapshotOperationRegistry()
	t.Cleanup(func() { transaction.RestoreOperationRegistry(savedOperations) })
	root := fmt.Sprintf("oproot-coarse-before-binder-%d", time.Now().UnixNano())
	binder := "binder"
	require.NoError(t, transaction.RegisterOperationDecomposer(root, func(_ context.Context, req transaction.DecomposeRequest) ([]transaction.ConfigOperation, error) {
		if req.Root != root {
			return nil, nil
		}
		return []transaction.ConfigOperation{{
			ID: "op-binder-start", Root: root, Owner: binder,
			Type: testOpSetProperty, Verb: transaction.VerbCreate,
			Target: transaction.ResourceRef{Kind: testResourceSysctl, Name: "session"},
		}, {
			// The label is this root's own, so no settlement rule waits on a
			// kernel event for it. The KIND is what puts it in phase 4.
			ID: "op-add-addressing", Root: root, Owner: binder,
			Type: testOpSetProperty, Verb: transaction.VerbCreate,
			Target:   transaction.ResourceRef{Kind: transaction.ResourceInterface, Name: "zdum0"},
			Produces: []transaction.ResourceRef{{Kind: transaction.ResourceInterface, Name: "zdum0"}},
		}}, nil
	}))

	oldTree := map[string]any{root: map[string]any{"value": "old"}}
	newTree := map[string]any{root: map[string]any{"value": "new"}}
	reactor := &mockReloadReactor{tree: oldTree}

	order := &orderRecorder{}
	plugins := []pluginDef{
		// The decomposing participant registers FIRST, which is the order
		// that put it ahead of its siblings before the placement landed.
		{name: binder, roots: []string{root}, order: order, configOps: []rpc.ConfigOperationDecl{{
			Root:       root,
			Decompose:  true,
			Operations: []rpc.ConfigOperationType{testOpSetProperty},
		}}},
		{name: "subsystem-a", roots: []string{root}, order: order},
		{name: "subsystem-b", roots: []string{root}, order: order},
	}
	s := newTestReloadServer(t, reactor, plugins)

	err := s.ReloadConfig(context.Background(), newTree)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(order.snapshot()) == 4 }, 2*time.Second, 10*time.Millisecond)

	calls := order.snapshot()
	require.Len(t, calls, 4)
	assert.Equal(t, []string{"op-add-addressing", "subsystem-a", "subsystem-b", "op-binder-start"}, calls,
		"the addressing arrives, then the coarse sections apply, then the binder starts; got order %v", calls)
}

type transactionTreeReactor struct {
	*mockReloadReactor
	candidate map[string]any
	txID      string
	released  bool
}

func (r *transactionTreeReactor) BindConfigTransaction(txID string, tree map[string]any) func() {
	r.candidate = tree
	r.txID = txID
	return func() { r.released = true }
}

// A reactor without a candidate file consumes the coordinator's full tree.
// Both an accepted reload and an abort during verify release its loan.
func TestReloadLendsWholeCandidateToReactor(t *testing.T) {
	for _, reject := range []bool{false, true} {
		t.Run(strconv.FormatBool(reject), func(t *testing.T) {
			old := map[string]any{"first": map[string]any{"value": "old"}, "second": map[string]any{"value": "unchanged"}}
			candidate := map[string]any{"first": map[string]any{"value": "new"}, "second": old["second"]}
			r := &transactionTreeReactor{mockReloadReactor: &mockReloadReactor{tree: old}}
			observer := pluginDef{name: "observer", roots: []string{"first"}}
			if reject {
				observer.verifyResp = &rpc.ConfigVerifyOutput{Status: rpc.StatusError, Error: "invalid setting"}
			}
			s := newTestReloadServer(t, r.mockReloadReactor, []pluginDef{observer})
			s.reactor = r
			err := s.ReloadConfig(context.Background(), candidate)
			if reject {
				require.ErrorContains(t, err, "invalid setting")
			} else {
				require.NoError(t, err)
			}
			require.NotEmpty(t, r.txID)
			require.Equal(t, candidate, r.candidate)
			require.True(t, r.released)
		})
	}
}

// TestReloadUsesRegisteredOperationDecomposer verifies that production reload
// wiring calls component-owned operation decomposers and uses operation RPCs
// instead of the legacy full-diff apply callback when operations are returned.
//
// VALIDATES: ReloadConfig -> registered decomposer -> operation verify/apply/commit callbacks.
// PREVENTS: Operation planning existing only behind test-only coordinator injection.
func TestReloadUsesRegisteredOperationDecomposer(t *testing.T) {
	savedOperations := transaction.SnapshotOperationRegistry()
	t.Cleanup(func() { transaction.RestoreOperationRegistry(savedOperations) })
	root := fmt.Sprintf("oproot-reload-operation-path-%d", time.Now().UnixNano())
	owner := "opowner"
	require.NoError(t, transaction.RegisterOperationDecomposer(root, func(_ context.Context, req transaction.DecomposeRequest) ([]transaction.ConfigOperation, error) {
		assert.Equal(t, root, req.Root)
		assert.Contains(t, req.ActiveRoot, "old")
		assert.Contains(t, req.CandidateRoot, "new")
		return []transaction.ConfigOperation{{ID: "op-reload-1", Root: root, Owner: owner, Type: testOpSetProperty, Verb: transaction.VerbModify, Target: transaction.ResourceRef{Kind: testResourceSysctl, Name: "test"}}}, nil
	}))

	oldTree := map[string]any{root: map[string]any{"value": "old"}}
	newTree := map[string]any{root: map[string]any{"value": "new"}}
	reactor := &mockReloadReactor{tree: oldTree}
	plugins := []pluginDef{{
		name:  owner,
		roots: []string{root},
		configOps: []rpc.ConfigOperationDecl{{
			Root:       root,
			Decompose:  true,
			Operations: []rpc.ConfigOperationType{testOpSetProperty},
		}},
	}}
	s := newTestReloadServer(t, reactor, plugins)

	err := s.ReloadConfig(context.Background(), newTree)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return plugins[0].responder.getOperationVerifyCalls() == 1 }, 2*time.Second, 10*time.Millisecond)
	require.Eventually(t, func() bool { return plugins[0].responder.getOperationApplyCalls() == 1 }, 2*time.Second, 10*time.Millisecond)
	require.Eventually(t, func() bool { return plugins[0].responder.getOperationCommitCalls() == 1 }, 2*time.Second, 10*time.Millisecond)
	assert.Equal(t, 0, plugins[0].responder.getApplyCalls(), "legacy config-apply must be skipped when operation path is used")
}

// TestReloadRejectsUndeclaredConfigOperation verifies production reload rejects
// operation-path commits when a plugin has not declared support for the
// operation callback it is about to receive.
//
// VALIDATES: Operation callbacks are exact-or-reject gated by Stage 1 declarations.
// PREVENTS: Undeclared operation callbacks being invoked by accident.
func TestReloadRejectsUndeclaredConfigOperation(t *testing.T) {
	savedOperations := transaction.SnapshotOperationRegistry()
	t.Cleanup(func() { transaction.RestoreOperationRegistry(savedOperations) })
	root := fmt.Sprintf("oproot-undeclared-operation-%d", time.Now().UnixNano())
	owner := "opowner-undeclared"
	require.NoError(t, transaction.RegisterOperationDecomposer(root, func(context.Context, transaction.DecomposeRequest) ([]transaction.ConfigOperation, error) {
		return []transaction.ConfigOperation{{ID: "op-undeclared-1", Root: root, Owner: owner, Type: testOpSetProperty, Verb: transaction.VerbModify, Target: transaction.ResourceRef{Kind: testResourceSysctl, Name: "test"}}}, nil
	}))

	oldTree := map[string]any{root: map[string]any{"value": "old"}}
	newTree := map[string]any{root: map[string]any{"value": "new"}}
	reactor := &mockReloadReactor{tree: oldTree}
	plugins := []pluginDef{{name: owner, roots: []string{root}}}
	s := newTestReloadServer(t, reactor, plugins)

	err := s.ReloadConfig(context.Background(), newTree)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not declare config operation")
	assert.Equal(t, 0, plugins[0].responder.getOperationApplyCalls())
}

// TestReloadUsesExternalOperationDecompose verifies a plugin that declares a
// decompose callback can provide operations over the same event/RPC bridge as
// internal decomposers.
//
// VALIDATES: Stage 1 ConfigOperations declarations drive external operation decomposition.
// PREVENTS: External operation callback support being stored but never read.
func TestReloadUsesExternalOperationDecompose(t *testing.T) {
	root := fmt.Sprintf("oproot-external-decompose-%d", time.Now().UnixNano())
	owner := "opowner-external"
	op := transaction.ConfigOperation{ID: "op-external-1", Root: root, Owner: owner, Type: testOpSetProperty, Verb: transaction.VerbModify, Target: transaction.ResourceRef{Kind: testResourceSysctl, Name: "test"}}

	oldTree := map[string]any{root: map[string]any{"value": "old"}}
	newTree := map[string]any{root: map[string]any{"value": "new"}}
	reactor := &mockReloadReactor{tree: oldTree}
	plugins := []pluginDef{{
		name:  owner,
		roots: []string{root},
		configOps: []rpc.ConfigOperationDecl{{
			Root:       root,
			Decompose:  true,
			Operations: []rpc.ConfigOperationType{testOpSetProperty},
		}},
	}}
	s := newTestReloadServer(t, reactor, plugins)
	plugins[0].responder.mu.Lock()
	plugins[0].responder.opDecomposeResp = &rpc.ConfigOperationDecomposeOutput{Status: rpc.StatusOK, Operations: []rpc.ConfigOperation{op}}
	plugins[0].responder.mu.Unlock()

	err := s.ReloadConfig(context.Background(), newTree)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return plugins[0].responder.getOperationDecomposeCalls() == 1 }, 2*time.Second, 10*time.Millisecond)
	require.Eventually(t, func() bool { return plugins[0].responder.getOperationApplyCalls() == 1 }, 2*time.Second, 10*time.Millisecond)
	assert.Equal(t, 0, plugins[0].responder.getApplyCalls(), "legacy config-apply must be skipped when external operation decompose returns operations")
}

// TestConfigTxBridgeDispatchesOperationApply verifies that operation apply
// stream events use the same bridge path as full-diff apply events: the bridge
// receives the per-plugin config event, calls the SDK/RPC operation callback,
// and publishes an operation ack back to the config namespace.
//
// VALIDATES: config operation apply event -> config-operation-apply RPC -> operation apply ack.
// PREVENTS: Operation executor events being registered but never reaching external plugins.
func TestConfigTxBridgeDispatchesOperationApply(t *testing.T) {
	t.Parallel()

	reactor := &mockReloadReactor{tree: map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}}
	plugins := []pluginDef{
		{name: "bgp", roots: []string{"bgp"}},
	}
	s := newTestReloadServer(t, reactor, plugins)
	gw := newConfigEventGateway(s)
	bridge := newConfigTxBridge(s, gw, []string{"bgp"}, map[string][]rpc.ConfigSection{})
	require.NoError(t, bridge.Subscribe(context.Background()))
	defer bridge.Close()

	ackCh := make(chan transaction.ConfigOperationApplyAck, 1)
	errCh := make(chan error, 1)
	unsub := gw.SubscribeConfigEvent(transaction.EventOperationApplyOK, func(payload []byte) {
		var ack transaction.ConfigOperationApplyAck
		if err := json.Unmarshal(payload, &ack); err != nil {
			errCh <- err
			return
		}
		ackCh <- ack
	})
	defer unsub()

	op := transaction.ConfigOperation{
		ID:    "op-1",
		Root:  "bgp",
		Owner: "bgp",
		Type:  testOpAddPeer,
		Verb:  transaction.VerbCreate,
		Target: transaction.ResourceRef{
			Kind: transaction.ResourcePeer,
			Peer: "192.0.2.1",
		},
		Params: transaction.ConfigOperationParams{Peer: "192.0.2.1"},
	}
	payload, err := json.Marshal(transaction.ConfigOperationApplyEvent{
		TransactionID: "tx-op",
		Operation:     op,
		DeadlineMS:    time.Now().Add(time.Second).UnixMilli(),
	})
	require.NoError(t, err)

	_, err = gw.EmitConfigEvent(transaction.EventOperationApplyFor("bgp"), payload)
	require.NoError(t, err)

	require.Eventually(t, func() bool { return plugins[0].responder.getOperationApplyCalls() == 1 }, 2*time.Second, 10*time.Millisecond)
	plugins[0].responder.mu.Lock()
	gotInput := plugins[0].responder.opApplyInput
	plugins[0].responder.mu.Unlock()
	assert.Equal(t, "tx-op", gotInput.TransactionID)
	assert.Equal(t, op.ID, gotInput.Operation.ID)
	assert.Equal(t, op.Type, gotInput.Operation.Type)

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case ack := <-ackCh:
		assert.Equal(t, "tx-op", ack.TransactionID)
		assert.Equal(t, "bgp", ack.Plugin)
		assert.Equal(t, op.ID, ack.OperationID)
		assert.Equal(t, transaction.CodeOK, ack.Status)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for operation apply ack")
	}
}

// TestConfigTxBridgeDispatchesOperationRollback verifies that executor rollback
// events reach the plugin operation rollback callback and produce a config ack.
//
// VALIDATES: config operation rollback event -> config-operation-rollback RPC -> operation rollback ack.
// PREVENTS: Executor rollback events being emitted without reaching plugin journals.
func TestConfigTxBridgeDispatchesOperationRollback(t *testing.T) {
	t.Parallel()

	reactor := &mockReloadReactor{tree: map[string]any{"interface": map[string]any{"eth0": map[string]any{}}}}
	plugins := []pluginDef{
		{name: "iface", roots: []string{"interface"}},
	}
	s := newTestReloadServer(t, reactor, plugins)
	gw := newConfigEventGateway(s)
	bridge := newConfigTxBridge(s, gw, []string{"iface"}, map[string][]rpc.ConfigSection{})
	require.NoError(t, bridge.Subscribe(context.Background()))
	defer bridge.Close()

	ackCh := make(chan transaction.ConfigOperationRollbackAck, 1)
	errCh := make(chan error, 1)
	unsub := gw.SubscribeConfigEvent(transaction.EventOperationRollbackOK, func(payload []byte) {
		var ack transaction.ConfigOperationRollbackAck
		if err := json.Unmarshal(payload, &ack); err != nil {
			errCh <- err
			return
		}
		ackCh <- ack
	})
	defer unsub()

	op := transaction.ConfigOperation{
		ID:    "op-rollback-1",
		Root:  "interface",
		Owner: "iface",
		Type:  testOpAddAddress,
		Verb:  transaction.VerbCreate,
		Target: transaction.ResourceRef{
			Kind:      transaction.ResourceAddress,
			Interface: "eth0",
			Address:   "192.0.2.1/32",
		},
	}
	payload, err := json.Marshal(transaction.ConfigOperationRollbackEvent{
		TransactionID: "tx-op-rollback",
		Operations:    []transaction.ConfigOperation{op},
		DeadlineMS:    time.Now().Add(time.Second).UnixMilli(),
	})
	require.NoError(t, err)

	_, err = gw.EmitConfigEvent(transaction.EventOperationRollbackFor("iface"), payload)
	require.NoError(t, err)

	require.Eventually(t, func() bool { return plugins[0].responder.getOperationRollbackCalls() == 1 }, 2*time.Second, 10*time.Millisecond)
	plugins[0].responder.mu.Lock()
	gotInput := plugins[0].responder.opRollbackInput
	plugins[0].responder.mu.Unlock()
	assert.Equal(t, "tx-op-rollback", gotInput.TransactionID)
	require.Len(t, gotInput.Operations, 1)
	assert.Equal(t, op.ID, gotInput.Operations[0].ID)

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case ack := <-ackCh:
		assert.Equal(t, "tx-op-rollback", ack.TransactionID)
		assert.Equal(t, "iface", ack.Plugin)
		assert.Equal(t, op.ID, ack.OperationID)
		assert.Equal(t, transaction.CodeOK, ack.Status)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for operation rollback ack")
	}
}

// TestConfigTxBridgeDispatchesOperationDecompose verifies operation decompose
// callbacks carry active root, candidate root, and diff context to the plugin.
//
// VALIDATES: config operation decompose event -> config-operation-decompose RPC -> operation decompose ack.
// PREVENTS: External plugins being unable to participate in component-owned decomposition.
func TestConfigTxBridgeDispatchesOperationDecompose(t *testing.T) {
	t.Parallel()

	reactor := &mockReloadReactor{tree: map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}}
	plugins := []pluginDef{{name: "bgp", roots: []string{"bgp"}}}
	s := newTestReloadServer(t, reactor, plugins)
	gw := newConfigEventGateway(s)
	bridge := newConfigTxBridge(s, gw, []string{"bgp"}, map[string][]rpc.ConfigSection{})
	require.NoError(t, bridge.Subscribe(context.Background()))
	defer bridge.Close()

	op := rpc.ConfigOperation{ID: "decomposed-1", Root: "bgp", Owner: "bgp", Type: testOpAddPeer, Verb: transaction.VerbCreate}
	plugins[0].responder.mu.Lock()
	plugins[0].responder.opDecomposeResp = &rpc.ConfigOperationDecomposeOutput{Status: rpc.StatusOK, Operations: []rpc.ConfigOperation{op}}
	plugins[0].responder.mu.Unlock()

	ackCh := make(chan transaction.ConfigOperationDecomposeAck, 1)
	unsub := gw.SubscribeConfigEvent(transaction.EventOperationDecomposeOK, func(payload []byte) {
		var ack transaction.ConfigOperationDecomposeAck
		require.NoError(t, json.Unmarshal(payload, &ack))
		ackCh <- ack
	})
	defer unsub()

	payload, err := json.Marshal(transaction.ConfigOperationDecomposeEvent{
		TransactionID: "tx-op-decompose",
		Root:          "bgp",
		ActiveRoot:    `{"bgp":{"router-id":"1.2.3.4"}}`,
		CandidateRoot: `{"bgp":{"router-id":"5.6.7.8"}}`,
		Diff:          transaction.DiffSection{Root: "bgp", Changed: `{"bgp/router-id":{"old":"1.2.3.4","new":"5.6.7.8"}}`},
		DeadlineMS:    time.Now().Add(time.Second).UnixMilli(),
	})
	require.NoError(t, err)

	_, err = gw.EmitConfigEvent(transaction.EventOperationDecomposeFor("bgp"), payload)
	require.NoError(t, err)

	require.Eventually(t, func() bool { return plugins[0].responder.getOperationDecomposeCalls() == 1 }, 2*time.Second, 10*time.Millisecond)
	plugins[0].responder.mu.Lock()
	gotInput := plugins[0].responder.opDecomposeInput
	plugins[0].responder.mu.Unlock()
	assert.Equal(t, "tx-op-decompose", gotInput.TransactionID)
	assert.Equal(t, "bgp", gotInput.Root)
	assert.Equal(t, "bgp", gotInput.Active.Root)
	assert.Contains(t, gotInput.Candidate.Data, "5.6.7.8")
	assert.Equal(t, "bgp", gotInput.Diff.Root)

	select {
	case ack := <-ackCh:
		assert.Equal(t, "tx-op-decompose", ack.TransactionID)
		assert.Equal(t, "bgp", ack.Plugin)
		require.Len(t, ack.Operations, 1)
		assert.Equal(t, op.ID, ack.Operations[0].ID)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for operation decompose ack")
	}
}

// TestConfigTxBridgeDispatchesOperationVerifyAndCommit verifies the remaining
// operation lifecycle callbacks used before and after execution.
//
// VALIDATES: operation verify and commit events reach SDK/RPC callbacks and ack.
// PREVENTS: Operation journals being applied without verify or finalization callbacks.
func TestConfigTxBridgeDispatchesOperationVerifyAndCommit(t *testing.T) {
	t.Parallel()

	reactor := &mockReloadReactor{tree: map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}}
	plugins := []pluginDef{{name: "bgp", roots: []string{"bgp"}}}
	s := newTestReloadServer(t, reactor, plugins)
	gw := newConfigEventGateway(s)
	bridge := newConfigTxBridge(s, gw, []string{"bgp"}, map[string][]rpc.ConfigSection{})
	require.NoError(t, bridge.Subscribe(context.Background()))
	defer bridge.Close()

	verifyAckCh := make(chan transaction.ConfigOperationVerifyAck, 1)
	verifyUnsub := gw.SubscribeConfigEvent(transaction.EventOperationVerifyOK, func(payload []byte) {
		var ack transaction.ConfigOperationVerifyAck
		require.NoError(t, json.Unmarshal(payload, &ack))
		verifyAckCh <- ack
	})
	defer verifyUnsub()
	commitAckCh := make(chan transaction.ConfigOperationCommitAck, 1)
	commitUnsub := gw.SubscribeConfigEvent(transaction.EventOperationCommitOK, func(payload []byte) {
		var ack transaction.ConfigOperationCommitAck
		require.NoError(t, json.Unmarshal(payload, &ack))
		commitAckCh <- ack
	})
	defer commitUnsub()

	op := transaction.ConfigOperation{ID: "verify-1", Root: "bgp", Owner: "bgp", Type: testOpAddPeer, Verb: transaction.VerbCreate}
	verifyPayload, err := json.Marshal(transaction.ConfigOperationVerifyEvent{TransactionID: "tx-op-lifecycle", Operation: op, DeadlineMS: time.Now().Add(time.Second).UnixMilli()})
	require.NoError(t, err)
	_, err = gw.EmitConfigEvent(transaction.EventOperationVerifyFor("bgp"), verifyPayload)
	require.NoError(t, err)

	commitPayload, err := json.Marshal(transaction.ConfigOperationCommitEvent{TransactionID: "tx-op-lifecycle", DeadlineMS: time.Now().Add(time.Second).UnixMilli()})
	require.NoError(t, err)
	_, err = gw.EmitConfigEvent(transaction.EventOperationCommitFor("bgp"), commitPayload)
	require.NoError(t, err)

	require.Eventually(t, func() bool { return plugins[0].responder.getOperationVerifyCalls() == 1 }, 2*time.Second, 10*time.Millisecond)
	require.Eventually(t, func() bool { return plugins[0].responder.getOperationCommitCalls() == 1 }, 2*time.Second, 10*time.Millisecond)
	plugins[0].responder.mu.Lock()
	gotVerify := plugins[0].responder.opVerifyInput
	gotCommit := plugins[0].responder.opCommitInput
	plugins[0].responder.mu.Unlock()
	assert.Equal(t, op.ID, gotVerify.Operation.ID)
	assert.Equal(t, "tx-op-lifecycle", gotCommit.TransactionID)

	select {
	case ack := <-verifyAckCh:
		assert.Equal(t, "tx-op-lifecycle", ack.TransactionID)
		assert.Equal(t, op.ID, ack.OperationID)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for operation verify ack")
	}
	select {
	case ack := <-commitAckCh:
		assert.Equal(t, "tx-op-lifecycle", ack.TransactionID)
		assert.Equal(t, "bgp", ack.Plugin)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for operation commit ack")
	}
}

// TestReloadRefusesAPluginOperationCarryingTheReservedSectionApplyLabel drives
// the reserved-label refusal from the door a plugin's payload arrives through.
// That door is a reload: its planner asks the plugin to decompose its own
// root, and reads the operations it answers with.
//
// The label belongs to the coarse node the orchestrator synthesizes. The
// executor sends a node carrying it to the participant's whole section apply.
// A plugin that emitted one would have its entire section applied under an
// operation's name, and with no per-operation verify. The plugin below
// declares the label as well, so the
// declaration check is not what refuses it.
//
// VALIDATES: validateOperationDeclarations refuses a plugin-supplied section-apply label at the planner.
// PREVENTS: a plugin reaching the section apply through an operation, which is
// the one route into the transaction that answers no per-operation callback.
func TestReloadRefusesAPluginOperationCarryingTheReservedSectionApplyLabel(t *testing.T) {
	root := fmt.Sprintf("oproot-reserved-section-apply-%d", time.Now().UnixNano())
	owner := "opowner-reserved"
	op := transaction.ConfigOperation{
		ID: "op-reserved-1", Root: root, Owner: owner,
		Type: transaction.OperationSectionApply, Verb: transaction.VerbModify,
		Target: transaction.ResourceRef{Kind: testResourceSysctl, Name: "test"},
	}

	oldTree := map[string]any{root: map[string]any{"value": "old"}}
	newTree := map[string]any{root: map[string]any{"value": "new"}}
	reactor := &mockReloadReactor{tree: oldTree}
	plugins := []pluginDef{{
		name:  owner,
		roots: []string{root},
		configOps: []rpc.ConfigOperationDecl{{
			Root:       root,
			Decompose:  true,
			Operations: []rpc.ConfigOperationType{transaction.OperationSectionApply},
		}},
	}}
	s := newTestReloadServer(t, reactor, plugins)
	plugins[0].responder.mu.Lock()
	plugins[0].responder.opDecomposeResp = &rpc.ConfigOperationDecomposeOutput{Status: rpc.StatusOK, Operations: []rpc.ConfigOperation{op}}
	plugins[0].responder.mu.Unlock()

	err := s.ReloadConfig(context.Background(), newTree)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "reserved type")
	assert.Equal(t, 0, plugins[0].responder.getApplyCalls(), "the refused operation must reach no section apply")
	assert.Equal(t, 0, plugins[0].responder.getOperationApplyCalls(), "the refused operation must reach no operation apply")
}

// TestReloadRefusesAPluginOperationDeclaringAResourceWithNoIdentity drives the
// blank-resource refusal from the same door. A Produces or Consumes entry is a
// claim about what the operation needs, and the graph matches those claims by
// identity. An entry with no identity would be read as every resource, which
// is how a hostile plugin would order itself against a whole transaction
// (ai/rules/principles.md).
//
// VALIDATES: ErrOperationBlankResource refuses a plugin's payload at the planner, not only at the helper.
// PREVENTS: an unidentified resource entry reaching BuildOperationGraph.
func TestReloadRefusesAPluginOperationDeclaringAResourceWithNoIdentity(t *testing.T) {
	root := fmt.Sprintf("oproot-blank-resource-%d", time.Now().UnixNano())
	owner := "opowner-blank"
	op := transaction.ConfigOperation{
		ID: "op-blank-1", Root: root, Owner: owner,
		Type: testOpSetProperty, Verb: transaction.VerbModify,
		Target:   transaction.ResourceRef{Kind: testResourceSysctl, Name: "test"},
		Consumes: []transaction.ResourceRef{{Kind: transaction.ResourceAddress}},
	}

	oldTree := map[string]any{root: map[string]any{"value": "old"}}
	newTree := map[string]any{root: map[string]any{"value": "new"}}
	reactor := &mockReloadReactor{tree: oldTree}
	plugins := []pluginDef{{
		name:  owner,
		roots: []string{root},
		configOps: []rpc.ConfigOperationDecl{{
			Root:       root,
			Decompose:  true,
			Operations: []rpc.ConfigOperationType{testOpSetProperty},
		}},
	}}
	s := newTestReloadServer(t, reactor, plugins)
	plugins[0].responder.mu.Lock()
	plugins[0].responder.opDecomposeResp = &rpc.ConfigOperationDecomposeOutput{Status: rpc.StatusOK, Operations: []rpc.ConfigOperation{op}}
	plugins[0].responder.mu.Unlock()

	err := s.ReloadConfig(context.Background(), newTree)
	require.Error(t, err)
	assert.ErrorIs(t, err, transaction.ErrOperationBlankResource)
	assert.Equal(t, 0, plugins[0].responder.getApplyCalls(), "the refused operation must reach no section apply")
	assert.Equal(t, 0, plugins[0].responder.getOperationApplyCalls(), "the refused operation must reach no operation apply")
}

// TestReloadTxCoordinatorCommittedBounded verifies that a plugin which never
// answers config-committed delays the reload by configCommittedTimeout and no
// more.
//
// VALIDATES: the committed RPC runs under its own deadline, so ReloadConfig
// returns while the plugin is still silent.
// PREVENTS: the reload blocking forever inside the synchronous committed
// publication on a plugin whose event loop is stuck.
func TestReloadTxCoordinatorCommittedBounded(t *testing.T) {
	t.Parallel()

	oldTree := map[string]any{"bgp": map[string]any{"router-id": "1.2.3.4"}}
	newTree := map[string]any{"bgp": map[string]any{"router-id": "5.6.7.8"}}
	reactor := &mockReloadReactor{tree: oldTree}
	s := newTestReloadServer(t, reactor, []pluginDef{{name: "rib", roots: []string{"bgp"}, ignoreCommitted: true}})

	done := make(chan error, 1)
	go func() { done <- s.ReloadConfig(context.Background(), newTree) }()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(3 * configCommittedTimeout):
		t.Fatal("ReloadConfig still blocked on an unanswered config-committed")
	}
}

// TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad proves that adding a
// config root whose plugin is not running yet runs VerifyPluginConfigMapTransition
// before restartDownPluginsForReload or autoLoadForReload starts the plugin,
// leaving running state intact when the verifier refuses.
//
// VALIDATES: spec-single-owner-reload-reconcile-1-tx-conformance AC-3, AC-4.
func TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	snap := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snap) })

	root := fmt.Sprintf("prestart-verify-%d", time.Now().UnixNano())
	pluginName := fmt.Sprintf("prestart-verify-plugin-%d", time.Now().UnixNano())
	var starts atomic.Int64
	var verifierCalls atomic.Int64
	refusedErr := errors.New("tbf is classless; set the root qdisc rate and remove classes and default-class")

	require.NoError(t, registry.Register(registry.Registration{
		Name:        pluginName,
		Description: "pre-start reload verifier test plugin",
		ConfigRoots: []string{root},
		CLIHandler:  func([]string) int { return 0 },
		InProcessConfigVerifier: func(sections []rpc.ConfigSection) error {
			verifierCalls.Add(1)
			for _, sec := range sections {
				if sec.Root == root && strings.Contains(sec.Data, `"invalid"`) {
					return refusedErr
				}
			}
			return nil
		},
		RunEngine: func(conn net.Conn) int {
			starts.Add(1)
			p := sdk.NewWithConn(pluginName, conn)
			_ = p.Run(context.Background(), &sdk.Registration{WantsConfig: []string{root}})
			return 0
		},
	}))

	initialTree := map[string]any{"bgp": map[string]any{"router-id": "192.0.2.1"}}
	s, _, reactor := newReloadDownServer(t, initialTree)

	badCandidate := map[string]any{
		"bgp": map[string]any{"router-id": "192.0.2.1"},
		root:  map[string]any{"mode": "invalid"},
	}
	err := s.ReloadConfig(context.Background(), badCandidate)
	require.Error(t, err)
	assert.Contains(t, err.Error(), refusedErr.Error())
	assert.GreaterOrEqual(t, verifierCalls.Load(), int64(1), "InProcessConfigVerifier must run on reload for a newly added root")
	assert.Equal(t, int64(0), starts.Load(), "plugin must not be started when its InProcessConfigVerifier refuses the candidate")
	assert.Equal(t, initialTree, reactor.GetConfigTree(), "running config tree must remain untouched")
	event := serverEventOf(CodeDoctorConfigReloadRefused)
	require.NotNil(t, event, "refused pre-start verify must raise doctor-config-reload-refused")
	assert.Equal(t, configReloadSubject, event.Subject)
	assert.Contains(t, event.Message, refusedErr.Error())
	assert.Contains(t, event.Message, "keeps the configuration it was running")
}
