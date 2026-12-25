// Design: docs/architecture/config/transaction-protocol.md -- operations with unchanged config sections.
// Design: docs/architecture/api/process-protocol.md -- transaction-scoped restore input reads.
// Related: reload_test.go -- the real reload coordinator with socket plugin responses.

package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

func TestReloadFilterRestoreCutsOverAfterOwnerApplyBeforeCommit(t *testing.T) {
	const (
		root  = "restore-operation-root"
		owner = "restore-operation-test"
	)
	previous := map[string]any{root: map[string]any{"value": "previous"}}
	candidate := map[string]any{root: map[string]any{"value": "candidate"}}
	plugins := []pluginDef{{
		name: owner, roots: []string{root}, configCompletion: true,
		configOps: []rpc.ConfigOperationDecl{{Root: root, Operations: []rpc.ConfigOperationType{transaction.OperationRestoreFilterInputs}}},
	}}
	s := newTestReloadServer(t, &mockReloadReactor{tree: previous}, plugins)
	ctx, complete := s.DeferReloadAcceptance(t.Context())
	t.Cleanup(func() { assert.NoError(t, complete(false)) })
	cutovers := 0
	plan := FilterRestorePlan{
		OwnerRoots: map[string]string{owner: root},
		Lookup:     func(string, string) (string, []byte, bool, error) { return "", nil, false, nil },
		Cutover: func(ctx context.Context, admission *RestoreBGPAdmission) (context.Context, error) {
			t.Cleanup(func() { admission.Finish(false) })
			cutovers++
			p := plugins[0].responder
			require.Equal(t, 1, p.getOperationVerifyCalls())
			require.Equal(t, 1, p.getOperationApplyCalls())
			require.Zero(t, p.getOperationCommitCalls())
			p.mu.Lock()
			config := p.opVerifyInput.Operation.Params.Config
			p.mu.Unlock()
			var sections []rpc.ConfigSection
			require.NoError(t, json.Unmarshal(config, &sections))
			require.Len(t, sections, 1)
			assert.Equal(t, root, sections[0].Root)
			assert.JSONEq(t, `{"restore-operation-root":{"value":"candidate"}}`, sections[0].Data)
			view := s.filterRestoreView.Load()
			require.NotNil(t, view)
			require.NotNil(t, view.participants[owner].conn)
			return ctx, nil
		},
	}
	require.NoError(t, s.ReloadConfigWithFilterRestore(ctx, candidate, nil, plan))
	require.Equal(t, 1, cutovers)
	require.NoError(t, complete(true))
	p := plugins[0].responder
	assert.Zero(t, p.getVerifyCalls())
	assert.Zero(t, p.getApplyCalls())
	assert.Equal(t, 1, p.getOperationCommitCalls())
	assert.Nil(t, s.filterRestoreView.Load())
}

func TestRestoreOperationDeliversExplicitRemovedSection(t *testing.T) {
	r := &serverFilterRestore{plan: FilterRestorePlan{OwnerRoots: map[string]string{"owner": "system/irr"}}}
	schema, err := yang.DefaultLoader()
	require.NoError(t, err)
	operations, err := r.operations(schema)
	require.NoError(t, err)
	require.Len(t, operations, 1)
	var sections []rpc.ConfigSection
	require.NoError(t, json.Unmarshal(operations[0].Params.Config, &sections))
	require.Equal(t, []rpc.ConfigSection{{Root: "system/irr", Data: "{}"}}, sections)
}

// VALIDATES: An input change with identical config maps reaches operation
// verify, apply, commit, then the outer acceptance receipt on a real reload.
// PREVENTS: The equal-map fast path acknowledging a config-only restore.
func TestReloadInputOperationsWithEqualConfig(t *testing.T) {
	const (
		root  = "restore-operation-root"
		owner = "restore-operation-test"
	)
	tree := map[string]any{root: map[string]any{"value": "same"}}
	reactor := &mockReloadReactor{tree: tree}
	plugins := []pluginDef{
		{
			name: owner, roots: []string{root}, configCompletion: true,
			configOps: []rpc.ConfigOperationDecl{{Root: root, Operations: []rpc.ConfigOperationType{testOpSetProperty}}},
		},
	}
	s := newTestReloadServer(t, reactor, plugins)
	operation := transaction.ConfigOperation{
		ID: "restore-operation", Root: root, Owner: owner, Type: testOpSetProperty,
		Verb: transaction.VerbModify, Target: transaction.ResourceRef{Kind: testResourceSysctl, Name: "restore-test"},
	}
	ctx, finish := s.DeferReloadAcceptance(t.Context())
	t.Cleanup(func() { assert.NoError(t, finish(false)) })
	require.NoError(t, s.reloadConfig(ctx, tree, nil, true, []transaction.ConfigOperation{operation}))

	responder := plugins[0].responder
	assert.Equal(t, 1, responder.getOperationVerifyCalls())
	assert.Equal(t, 1, responder.getOperationApplyCalls())
	assert.Equal(t, 1, responder.getOperationCommitCalls())
	assert.Zero(t, responder.getApplyCalls())
	responder.mu.Lock()
	beforeAccept := len(responder.completeInputs)
	responder.mu.Unlock()
	assert.Zero(t, beforeAccept, "plugin completion must wait for the outer decision")

	require.NoError(t, finish(true))
	responder.mu.Lock()
	defer responder.mu.Unlock()
	require.Len(t, responder.completeInputs, 1)
	assert.True(t, responder.completeInputs[0].Accepted)
	assert.NotEmpty(t, responder.completeInputs[0].TransactionID)
}

// VALIDATES: A scoped read on the actual socket reaches the staged record only
// for the captured process and connection, only while its transaction lives.
// PREVENTS: Keeping a grant by registration name after the endpoint respawns.
func TestRestoreViewCapturesProcessAndConnection(t *testing.T) {
	const (
		owner = "restore-view-incarnation-test"
		txID  = "restore-incarnation"
	)
	statestore.RegisterPluginReadKeys(owner, zefs.KeyIRRSet)
	useStateTestStore(t)
	ctx, cancel := stateRPCContext(t)
	defer cancel()
	s := newTestReloadServer(t, &mockReloadReactor{}, nil)
	s.procManager.Store(process.NewProcessManager(nil))
	proc, conn, old := newRestoreViewSocket(t, s, owner, owner)
	_, _, foreign := newRestoreViewSocket(t, s, owner, "restore-view-foreign-test")
	original := zefs.KeyIRRSet.Key("AS-RESTORE-TEST")
	native := []byte("running")
	captured := []byte("staged")
	require.NoError(t, statestore.Write(original, native))
	digest := sha256.Sum256([]byte(original))
	hash := hex.EncodeToString(digest[:])
	key := "meta/filter-restore-view/" + txID + "/" + hash
	binder, ok := any(s).(interface {
		openFilterRestoreView(context.Context, string, map[string]reloadParticipant, func(string, string) (string, []byte, bool, error), ...func(string, int) ([]byte, bool, error)) (func(), error)
	})
	require.True(t, ok, "restore input scope must be bound to a real reload")
	scope, stopScope := context.WithCancel(ctx)
	defer stopScope()
	lookup := func(registration, requested string) (string, []byte, bool, error) {
		if registration != owner || requested != hash {
			t.Errorf("unexpected scoped lookup by %q for %q", registration, requested)
			return "", nil, false, nil
		}
		return original, captured, true, nil
	}
	release, err := binder.openFilterRestoreView(scope, txID, map[string]reloadParticipant{owner: {proc: proc, conn: conn}}, lookup)
	require.NoError(t, err)
	defer release()

	value, found, err := old.StateGet(ctx, key)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, captured, value)
	value, found, err = old.StateGet(ctx, original)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, native, value, "ordinary state must stay on the active record")
	_, _, err = foreign.StateGet(ctx, key)
	require.Error(t, err, "an alias with the same registration is still a different endpoint")

	proc.SetConn(nil)
	_, _, err = old.StateGet(ctx, key)
	require.Error(t, err, "the original socket cannot read after its connection is replaced")
	proc.SetConn(conn)
	pm := s.procManager.Load()
	if err := pm.Remove(keytest.Default(owner)); err != nil {
		t.Error(err)
	}
	replacementProc, replacementConn, replacement := newRestoreViewSocket(t, s, owner, owner)
	require.Same(t, replacementProc, pm.Get(keytest.Default(owner)))
	_, _, err = replacement.StateGet(ctx, key)
	require.Error(t, err, "a new process cannot inherit an old transaction's view")
	_, _, err = old.StateGet(ctx, key)
	require.Error(t, err, "an endpoint detached from the manager can no longer read")
	release()

	const nextTxID = "restore-cancellation"
	nextKey := "meta/filter-restore-view/" + nextTxID + "/" + hash
	current := map[string]reloadParticipant{owner: {proc: replacementProc, conn: replacementConn}}
	releaseNext, err := binder.openFilterRestoreView(scope, nextTxID, current, lookup)
	require.NoError(t, err)
	defer releaseNext()
	value, found, err = replacement.StateGet(ctx, nextKey)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, captured, value)
	stopScope()
	_, _, err = replacement.StateGet(ctx, nextKey)
	require.Error(t, err, "cancellation must revoke before callers release the scoped view")
}

func newRestoreViewSocket(t *testing.T, s *Server, registration, name string) (*process.Process, *ipc.PluginConn, *sdk.Plugin) {
	t.Helper()
	client, engine := net.Pipe()
	conn := ipc.NewPluginConn(engine, engine)
	proc := process.NewProcess(plugin.PluginConfig{Name: name, CompiledPlugin: registration, Internal: true})
	proc.SetConn(conn)
	proc.SetRunning(true)
	require.NoError(t, s.procManager.Load().Add(keytest.Default(name), proc))
	p := sdk.NewWithConn(name, client)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			request, err := conn.ReadRequest(s.ctx)
			if err != nil {
				return
			}
			s.serveEngineOpJSON(proc, conn, request, lookupEngineOp(request.Method))
		}
	}()
	t.Cleanup(func() {
		assert.NoError(t, p.Close())
		assert.NoError(t, engine.Close())
		<-done
	})
	return proc, conn, p
}

// VALIDATES: A filter restore owner that respawns after the reload transaction
// has ended (while s.filterRestore stays held for background firewall recovery)
// configures normally instead of entering private mode awaiting ConfigComplete.
// PREVENTS: Trapping a respawned filter owner in private mode forever during recoverPrevious.
func TestFilterRestoreRespawnAfterTransactionEndConfiguresNormally(t *testing.T) {
	const (
		root  = "restore-respawn-root"
		owner = "restore-respawn-owner"
	)
	previous := map[string]any{root: map[string]any{"value": "previous"}}
	candidate := map[string]any{root: map[string]any{"value": "candidate"}}
	plugins := []pluginDef{{
		name: owner, roots: []string{root}, configCompletion: true,
		configOps: []rpc.ConfigOperationDecl{{Root: root, Operations: []rpc.ConfigOperationType{transaction.OperationRestoreFilterInputs}}},
	}}
	s := newTestReloadServer(t, &mockReloadReactor{tree: previous}, plugins)
	ctx, complete := s.DeferReloadAcceptance(t.Context())
	var admission *RestoreBGPAdmission
	plan := FilterRestorePlan{
		OwnerRoots: map[string]string{owner: root},
		Lookup:     func(string, string) (string, []byte, bool, error) { return "", nil, false, nil },
		Cutover: func(ctx context.Context, a *RestoreBGPAdmission) (context.Context, error) {
			admission = a
			return ctx, nil
		},
	}
	t.Cleanup(func() {
		if admission != nil {
			admission.Finish(false)
		}
	})
	require.NoError(t, s.ReloadConfigWithFilterRestore(ctx, candidate, nil, plan))
	require.NotNil(t, admission)

	deliverToRespawn := func() []rpc.ConfigSection {
		t.Helper()
		engineConn, pluginMux := newDriverPipe(t)
		proc := process.NewProcess(plugin.PluginConfig{Name: owner, CompiledPlugin: owner, Internal: true})
		proc.SetConn(engineConn)
		proc.SetRegistration(&plugin.PluginRegistration{Name: owner, WantsConfigRoots: []string{root}})
		pm := s.procManager.Load()
		orig := pm.Get(keytest.Default(owner))
		if err := pm.Remove(keytest.Default(owner)); err != nil {
			t.Error(err)
		}
		require.NoError(t, pm.Add(keytest.Default(owner), proc))
		defer func() {
			if err := pm.Remove(keytest.Default(owner)); err != nil {
				t.Error(err)
			}
			if orig != nil {
				require.NoError(t, pm.Add(keytest.Default(owner), orig))
			}
		}()

		seen := make(chan []rpc.ConfigSection, 1)
		go func() {
			select {
			case req := <-pluginMux.Requests():
				var input rpc.ConfigureInput
				if err := json.Unmarshal(req.Params, &input); err == nil {
					seen <- input.Sections
				}
				_ = pluginMux.SendOK(t.Context(), req.ID) //nolint:errcheck // test plugin side
			case <-t.Context().Done():
			}
		}()
		require.NoError(t, s.deliverConfigRPC(t.Context(), proc))
		return <-seen
	}

	// While the transaction is still pending acceptance, a respawn stays private.
	activeRestore := s.filterRestore.Load()
	require.NotNil(t, activeRestore)
	require.True(t, activeRestore.transactionActive.Load())
	require.True(t, transaction.HasFilterRestoreStartup(deliverToRespawn()))

	// End the transaction (abort/rollback) while keeping s.filterRestore held
	// as recoverPrevious does when firewall rollback is still retrying.
	require.NoError(t, complete(false))
	require.NotNil(t, s.filterRestore.Load(), "s.filterRestore stays held until background recovery settles")
	require.False(t, activeRestore.transactionActive.Load(), "transaction is no longer active after rollback completes")
	require.False(t, transaction.HasFilterRestoreStartup(deliverToRespawn()),
		"respawned owner must configure normally once no ConfigComplete will ever be sent")
}

// TestFilterRestoreOperationsIncludeConfigReads proves serverFilterRestore.operations
// delivers an owner's declared ConfigReads alongside its primary restore root so
// consumers like firewall receive policy/address-group during live restore verify.
//
// VALIDATES: ConfigSectionRootsOf delivery in restore-filter-inputs operations.
// PREVENTS: live config restore verify failing with "no address group ... is defined"
// when a restored firewall references a restored policy address-group.
func TestFilterRestoreOperationsIncludeConfigReads(t *testing.T) {
	const (
		owner     = "restore-reads-consumer"
		ownedRoot = "restore-consumer-owned"
		readRoot  = "restore-consumer-read"
	)
	snap := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snap) })
	require.NoError(t, registry.Register(registry.Registration{
		Name:        owner,
		Description: "test restore reads consumer",
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
		ConfigRoots: []string{ownedRoot},
		ConfigReads: []string{readRoot},
	}))

	r := &serverFilterRestore{
		plan: FilterRestorePlan{
			OwnerRoots: map[string]string{owner: ownedRoot},
		},
		candidate: map[string]any{
			ownedRoot: map[string]any{"enabled": true},
			readRoot:  map[string]any{"group": "restore"},
		},
	}
	ops, err := r.operations(&yang.Resolved{})
	require.NoError(t, err)
	require.Len(t, ops, 1)

	var sections []rpc.ConfigSection
	require.NoError(t, json.Unmarshal(ops[0].Params.Config, &sections))
	roots := make([]string, 0, len(sections))
	for _, sec := range sections {
		roots = append(roots, sec.Root)
	}
	require.Equal(t, []string{ownedRoot, readRoot}, roots)
}
