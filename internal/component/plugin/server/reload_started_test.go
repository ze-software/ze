// Design: docs/architecture/config/apply-ordering.md -- the config a plugin that a reload starts runs first
// Related: reload_started.go -- the code under test
// Related: routing_activate_consumer_test.go -- a started plugin that waits for a started protocol

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	objectRoot   = "startedobjects"
	objectOwner  = "started-objects"
	followRoot   = "startedfollow"
	followOwner  = "started-follower"
	siblingRoot  = "startedsibling"
	siblingOwner = "started-sibling"

	objectA = "object-a"
	objectB = "object-b"

	opMakeObject rpc.ConfigOperationType = "make-object"
	opDropObject rpc.ConfigOperationType = "drop-object"
	opBindObject rpc.ConfigOperationType = "bind-object"

	resourceObject rpc.ResourceKind = "test-object"
)

// objectKernel holds objects as a kernel does: a second make of one object is refused, and an
// object outlives the plugin that made it. log is what happened, in order.
//
// A test sets undo to run before the owner takes back operations, bind to run before the
// follower binds, and budget to the seconds that the owner asks for an apply. It MUST set them
// before the reload.
type objectKernel struct {
	mu   sync.Mutex
	made map[string]bool
	log  []string

	undo   func() error
	bind   func()
	budget int

	// origins has why each reload that asked for a plan runs.
	origins []transaction.ReloadOrigin

	// refused has the objects that were there at each receipt of a refused transaction.
	refused [][]string
}

func (k *objectKernel) record(line string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.log = append(k.log, line)
}

func (k *objectKernel) add(name string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.made[name] {
		return fmt.Errorf("object %s exists", name)
	}
	k.made[name] = true
	k.log = append(k.log, "add "+name)
	return nil
}

func (k *objectKernel) remove(name string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.made[name] {
		return fmt.Errorf("object %s does not exist", name)
	}
	delete(k.made, name)
	k.log = append(k.log, "remove "+name)
	return nil
}

// become makes the kernel hold exactly the objects of wanted.
func (k *objectKernel) become(wanted []string) error {
	held := k.objects()
	for _, name := range held {
		if !slices.Contains(wanted, name) {
			if err := k.remove(name); err != nil {
				return err
			}
		}
	}
	for _, name := range wanted {
		if !slices.Contains(held, name) {
			if err := k.add(name); err != nil {
				return err
			}
		}
	}
	return nil
}

func (k *objectKernel) objects() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Sorted(maps.Keys(k.made))
}

func (k *objectKernel) events() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.log)
}

// objectsIn answers the objects that the JSON of a config names.
func objectsIn(data string) []string {
	var names []string
	for _, name := range []string{objectA, objectB} {
		if strings.Contains(data, `"`+name+`"`) {
			names = append(names, name)
		}
	}
	return names
}

func objectsOfSections(sections []sdk.ConfigSection) []string {
	for _, section := range sections {
		if section.Root == objectRoot {
			return objectsIn(section.Data)
		}
	}
	return nil
}

// startedTree is a config whose follower binds bound, with the given objects.
func startedTree(bound string, objects ...string) map[string]any {
	tree := map[string]any{followRoot: map[string]any{"binds": bound}}
	if len(objects) > 0 {
		held := make(map[string]any, len(objects))
		for _, name := range objects {
			held[name] = map[string]any{}
		}
		tree[objectRoot] = map[string]any{"object": held}
	}
	return tree
}

func objectOperation(kind rpc.ConfigOperationType, verb transaction.OperationVerb, name string) transaction.ConfigOperation {
	object := transaction.ResourceRef{Kind: resourceObject, Name: name}
	return transaction.ConfigOperation{
		ID: string(kind) + "-" + name, Root: objectRoot, Owner: objectOwner, Type: kind, Verb: verb,
		Target: object, Produces: []transaction.ResourceRef{object},
	}
}

// decompose plans from the two sides, and plans no make of an object that is there already, as
// the interface component does.
func (k *objectKernel) decompose(_ context.Context, req transaction.DecomposeRequest) ([]transaction.ConfigOperation, error) {
	k.mu.Lock()
	k.origins = append(k.origins, req.Origin)
	k.mu.Unlock()
	held := k.objects()
	active, candidate := objectsIn(req.ActiveRoot), objectsIn(req.CandidateRoot)
	var operations []transaction.ConfigOperation
	for _, name := range active {
		if !slices.Contains(candidate, name) {
			operations = append(operations, objectOperation(opDropObject, transaction.VerbDestroy, name))
		}
	}
	for _, name := range candidate {
		if slices.Contains(active, name) || slices.Contains(held, name) {
			continue
		}
		operations = append(operations, objectOperation(opMakeObject, transaction.VerbCreate, name))
	}
	return operations, nil
}

// decomposeFollower answers one operation for each change of its root, whatever the direction.
func decomposeFollower(_ context.Context, req transaction.DecomposeRequest) ([]transaction.ConfigOperation, error) {
	if req.ActiveRoot == req.CandidateRoot {
		return nil, nil
	}
	return []transaction.ConfigOperation{{
		ID: string(opBindObject), Root: followRoot, Owner: followOwner, Type: opBindObject, Verb: transaction.VerbCreate,
		Target:   transaction.ResourceRef{Kind: "test-binding", Name: objectA},
		Consumes: []transaction.ResourceRef{{Kind: resourceObject, Name: objectA}, {Kind: resourceObject, Name: objectB}},
	}}, nil
}

// runObjectOwner is a plugin that makes its objects at Stage 2 and leaves them when it stops,
// as the interface plugin does with its interfaces.
func runObjectOwner(kernel *objectKernel) func(net.Conn) int {
	return func(conn net.Conn) int {
		p := sdk.NewWithConn(objectOwner, conn)
		var verified, previous []string
		p.OnConfigure(func(sections []sdk.ConfigSection) error {
			for _, name := range objectsOfSections(sections) {
				if slices.Contains(kernel.objects(), name) {
					continue
				}
				if err := kernel.add(name); err != nil {
					return err
				}
			}
			return nil
		})
		p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
			verified = objectsOfSections(sections)
			return nil
		})
		p.OnConfigApply(func([]sdk.ConfigDiffSection) error {
			kernel.record("section apply")
			previous = kernel.objects()
			return kernel.become(verified)
		})
		p.OnConfigRollback(func(string) error { return kernel.become(previous) })
		p.OnConfigOperationVerify(func(sdk.ConfigOperationVerifyInput) error { return nil })
		p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
			kernel.record(input.Operation.ID)
			change := kernel.add
			if input.Operation.Type == opDropObject {
				change = kernel.remove
			}
			if err := change(input.Operation.Target.Name); err != nil {
				return nil, err
			}
			return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
		})
		p.OnConfigOperationRollback(func(input sdk.ConfigOperationRollbackInput) error {
			if kernel.undo != nil {
				if err := kernel.undo(); err != nil {
					return err
				}
			}
			for i := range input.Operations {
				change := kernel.remove
				if input.Operations[i].Type == opDropObject {
					change = kernel.add
				}
				if err := change(input.Operations[i].Target.Name); err != nil {
					return err
				}
			}
			return nil
		})
		p.OnConfigOperationCommit(func(sdk.ConfigOperationCommitInput) error { return nil })
		p.OnConfigComplete(func(_ context.Context, input sdk.ConfigCompleteInput) error {
			if !input.Accepted {
				left := kernel.objects()
				kernel.mu.Lock()
				kernel.refused = append(kernel.refused, left)
				kernel.mu.Unlock()
			}
			return nil
		})
		defer func() { _ = p.Close() }() // Teardown: Run's result is what the fixture reports.
		if err := p.Run(context.Background(), &sdk.Registration{
			WantsConfig: []string{objectRoot},
			ApplyBudget: kernel.budget,
			ConfigOperations: []sdk.ConfigOperationDecl{{
				Root: objectRoot, Operations: []sdk.ConfigOperationType{opMakeObject, opDropObject},
			}},
		}); err != nil {
			return 1
		}
		return 0
	}
}

// refusal says where the follower refuses a change of its root.
type refusal string

const (
	refuseNothing refusal = ""
	refuseVerify  refusal = "verify"
	refuseApply   refusal = "apply"
)

var errFollowerRefuses = errors.New("the follower refuses")

// runFollower is a plugin that ran before the reload and binds an object. Its bind fails when
// the object is absent.
func runFollower(kernel *objectKernel, refuse refusal) func(net.Conn) int {
	return func(conn net.Conn) int {
		p := sdk.NewWithConn(followOwner, conn)
		p.OnConfigure(func([]sdk.ConfigSection) error { return nil })
		p.OnConfigVerify(func([]sdk.ConfigSection) error {
			if refuse == refuseVerify {
				return errFollowerRefuses
			}
			return nil
		})
		p.OnConfigApply(func([]sdk.ConfigDiffSection) error { return nil })
		p.OnConfigOperationVerify(func(sdk.ConfigOperationVerifyInput) error { return nil })
		p.OnConfigOperationApply(func(sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
			if refuse == refuseApply {
				return nil, errFollowerRefuses
			}
			if !slices.Contains(kernel.objects(), objectA) {
				return nil, fmt.Errorf("no object %s to bind", objectA)
			}
			if kernel.bind != nil {
				kernel.bind()
			}
			kernel.record("bind")
			return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
		})
		p.OnConfigOperationRollback(func(sdk.ConfigOperationRollbackInput) error { return nil })
		p.OnConfigOperationCommit(func(sdk.ConfigOperationCommitInput) error { return nil })
		p.OnConfigComplete(func(context.Context, sdk.ConfigCompleteInput) error { return nil })
		defer func() { _ = p.Close() }() // Teardown: Run's result is what the fixture reports.
		if err := p.Run(context.Background(), &sdk.Registration{
			WantsConfig: []string{followRoot},
			ConfigOperations: []sdk.ConfigOperationDecl{{
				Root: followRoot, Operations: []sdk.ConfigOperationType{opBindObject},
			}},
		}); err != nil {
			return 1
		}
		return 0
	}
}

// newStartedServer answers a server that runs the config running with the plugins named in
// started. A reload that adds objectRoot starts the object owner.
func newStartedServer(t *testing.T, running map[string]any, refuse refusal, started ...string) (*Server, *objectKernel) {
	t.Helper()
	isolateOperationRegistry(t)
	transaction.RestoreOperationRegistry(transaction.OperationRegistrySnapshot{})
	kernel := &objectKernel{made: make(map[string]bool)}
	require.NoError(t, transaction.RegisterOperationDecomposer(objectRoot, kernel.decompose))
	require.NoError(t, transaction.RegisterOperationDecomposer(followRoot, decomposeFollower))
	snapshot := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snapshot) })

	require.NoError(t, registry.Register(registry.Registration{
		Name: objectOwner, Description: "makes objects that outlive it", ConfigRoots: []string{objectRoot},
		CLIHandler: func([]string) int { return 0 }, RunEngine: runObjectOwner(kernel),
	}))
	require.NoError(t, registry.Register(registry.Registration{
		Name: followOwner, Description: "binds an object", ConfigRoots: []string{followRoot},
		CLIHandler: func([]string) int { return 0 }, RunEngine: runFollower(kernel, refuse),
	}))

	s, _ := newLifecycleStartupServer(t)
	r := &removalRecoveryReactor{}
	r.tree = running
	s.reactor = r
	configs := make([]plugin.PluginConfig, 0, len(started))
	for _, name := range started {
		configs = append(configs, plugin.PluginConfig{Name: name, Internal: true, Encoder: plugin.EncodingJSON})
	}
	require.NoError(t, s.runPluginPhase(configs))
	return s, kernel
}

var errSiblingRefuses = errors.New("the sibling refuses")

// registerSibling registers a plugin that refuses its config at startup. dependencies puts it
// in a later startup tier than the plugins it names.
func registerSibling(t *testing.T, dependencies ...string) {
	t.Helper()
	require.NoError(t, registry.Register(registry.Registration{
		Name: siblingOwner, Description: "refuses its config at startup", ConfigRoots: []string{siblingRoot},
		Dependencies: dependencies,
		CLIHandler:   func([]string) int { return 0 },
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(siblingOwner, conn)
			p.OnConfigure(func([]sdk.ConfigSection) error { return errSiblingRefuses })
			defer func() { _ = p.Close() }() // Teardown: Run's result is what the fixture reports.
			if err := p.Run(context.Background(), &sdk.Registration{WantsConfig: []string{siblingRoot}}); err != nil {
				return 1
			}
			return 0
		},
	}))
}

// VALIDATES: a commit that adds the section of a plugin that does not run is accepted. The
// startup of the plugin makes nothing, and one operation of the transaction makes its object.
// The operation of a plugin that ran before and needs the object runs after it.
// PREVENTS: the first `interface` section of a running router refused because the interface
// it adds exists.
//
// MUTATION: without `running: runningBeforeReload(ctx)` in startAutoLoadedWithMode the startup
// makes the object, and no make-object is in the events.
func TestReloadMakesTheObjectsOfAStartedPluginOnce(t *testing.T) {
	s, kernel := newStartedServer(t, startedTree("nothing"), refuseNothing, followOwner)

	require.NoError(t, s.ReloadConfig(t.Context(), startedTree(objectA, objectA)))

	require.Equal(t, []string{string(opMakeObject) + "-" + objectA, "add " + objectA, "bind"}, kernel.events())
	require.Equal(t, []string{objectA}, kernel.objects())
}

// VALIDATES: when another plugin refuses that commit, at its verify or at its apply, the
// object is gone, the plugin the reload started is stopped, and the rollback is complete.
// PREVENTS: an interface of a refused commit left on the router, with no plugin that knows it.
//
// MUTATION: without `running: runningBeforeReload(ctx)` in startAutoLoadedWithMode the object
// that the startup makes stays, because no rollback knows it.
func TestReloadRefusedLaterRemovesTheObjectsOfAStartedPlugin(t *testing.T) {
	for _, refuse := range []refusal{refuseVerify, refuseApply} {
		t.Run(string(refuse), func(t *testing.T) {
			running := startedTree("nothing")
			s, kernel := newStartedServer(t, running, refuse, followOwner)

			err := s.ReloadConfig(t.Context(), startedTree(objectA, objectA))

			require.ErrorContains(t, err, errFollowerRefuses.Error())
			var incomplete *transaction.IncompleteRollbackError
			require.False(t, errors.As(err, &incomplete), "the rollback is complete: %v", err)
			require.Empty(t, kernel.objects(), "events: %v", kernel.events())
			require.Nil(t, s.procManager.Load().Get(keytest.Default(objectOwner)), "the started plugin is stopped")
			require.Equal(t, running, s.reactor.GetConfigTree())
		})
	}
}

// VALIDATES: a refused commit leaves an object that was there before Ze touched it, and
// removes the one that Ze made beside it.
// PREVENTS: the address through which the operator reaches the router taken away by the undo
// of a commit that only named it.
//
// MUTATION: without `running: runningBeforeReload(ctx)` in startAutoLoadedWithMode object-b
// stays. An undo planned from the two configs, as the first fix ran, removes object-a too.
func TestReloadRefusedKeepsAnObjectThatWasThereBefore(t *testing.T) {
	s, kernel := newStartedServer(t, startedTree("nothing"), refuseApply, followOwner)
	require.NoError(t, kernel.add(objectA))

	err := s.ReloadConfig(t.Context(), startedTree(objectA, objectA, objectB))

	require.ErrorContains(t, err, errFollowerRefuses.Error())
	require.Contains(t, kernel.events(), "add "+objectB, "the commit got as far as its operations")
	require.Equal(t, []string{objectA}, kernel.objects(), "events: %v", kernel.events())
}

// VALIDATES: a commit rejected after its transaction committed removes the object it made, and
// leaves the one that was there before.
// PREVENTS: the same loss when a later step of the hub refuses the commit. It also prevents a
// started plugin that stops with no word of the rejection: the interface plugin gives a route
// back only at that receipt.
//
// MUTATION: drop rejectBeforeStop from restoreReload, and refused is empty.
//
// MUTATION: without `running: runningBeforeReload(ctx)` in startAutoLoadedWithMode object-b has
// no operation journal, and the reverse transaction drops both objects.
func TestReloadRejectedAfterCommitRemovesTheObjectsOfAStartedPlugin(t *testing.T) {
	running := startedTree("nothing")
	s, kernel := newStartedServer(t, running, refuseNothing, followOwner)
	require.NoError(t, kernel.add(objectA))

	ctx, finish := s.DeferReloadAcceptance(t.Context())
	require.NoError(t, s.ReloadConfig(ctx, startedTree(objectA, objectA, objectB)))
	require.Equal(t, []string{objectA, objectB}, kernel.objects())

	require.NoError(t, finish(false))
	require.Equal(t, []string{objectA}, kernel.objects(), "events: %v", kernel.events())
	kernel.mu.Lock()
	refused := kernel.refused
	kernel.mu.Unlock()
	require.Equal(t, [][]string{{objectA}}, refused, "one receipt, after the undo")
	require.Nil(t, s.procManager.Load().Get(keytest.Default(objectOwner)), "the started plugin is stopped")
	require.Equal(t, running, s.reactor.GetConfigTree())
}

// VALIDATES: the plan of a reload is told why the reload runs: what its context says, and that
// it restores a rejected commit when there is no journal to do that from.
// PREVENTS: a plan that takes the restore for the choice of the operator, and removes what the
// rejected commit took over.
//
// MUTATION: drop Origin from the DecomposeRequest in decomposeRoots, or WithReloadOrigin from
// restoreReload.
func TestPlanIsToldWhyTheReloadRuns(t *testing.T) {
	s, kernel := newStartedServer(t, startedTree("nothing"), refuseNothing, objectOwner, followOwner)
	require.NoError(t, kernel.add(objectA)) // So the commit takes it over, and has no operation to undo.
	origin := transaction.ReloadOrigin{Cause: transaction.ReloadReverts, Trial: 3}

	ctx, finish := s.DeferReloadAcceptance(transaction.WithReloadOrigin(t.Context(), origin))
	require.NoError(t, s.ReloadConfig(ctx, startedTree("nothing", objectA)))
	require.NotEmpty(t, kernel.origins)
	for _, got := range kernel.origins {
		require.Equal(t, origin, got)
	}

	kernel.origins = nil
	require.NoError(t, finish(false))
	require.NotEmpty(t, kernel.origins)
	for _, got := range kernel.origins {
		require.Equal(t, transaction.ReloadOrigin{Cause: transaction.ReloadRejected}, got)
	}
}

// VALIDATES: when a second plugin of the same reload does not start, the first one made
// nothing. It is so when both start in one tier, where the first can wait at the barrier and
// never reach its running stage, and when the second starts in a later tier.
// PREVENTS: an object left behind with no plugin that knows it, and with no report.
//
// MUTATION: without `running: runningBeforeReload(ctx)` in startAutoLoadedWithMode the startup
// of the first plugin adds the object, which stays.
func TestReloadWhoseStartupFailsLeavesNoObject(t *testing.T) {
	for name, dependencies := range map[string][]string{"same tier": nil, "later tier": {objectOwner}} {
		t.Run(name, func(t *testing.T) {
			s, kernel := newStartedServer(t, startedTree("nothing"), refuseNothing, followOwner)
			registerSibling(t, dependencies...)
			candidate := startedTree("nothing", objectA)
			candidate[siblingRoot] = map[string]any{"enabled": "true"}

			err := s.ReloadConfig(t.Context(), candidate)

			require.ErrorContains(t, err, errSiblingRefuses.Error())
			require.Empty(t, kernel.events())
			require.Empty(t, kernel.objects())
			require.Nil(t, s.procManager.Load().Get(keytest.Default(objectOwner)), "the started plugin is stopped")
		})
	}
}

// VALIDATES: an undo that fails makes the rollback incomplete, and the error names the
// operation that is not undone and why. The next commit of the same object is accepted: it
// takes over what the failed undo left.
// PREVENTS: a leftover that nothing reports, and that refuses every later commit.
//
// MUTATION: without the IncompleteRollbackError in rollbackApplied (executor.go) the error is
// not of that type.
func TestReloadWhoseUndoFailsNamesWhatIsLeft(t *testing.T) {
	s, kernel := newStartedServer(t, startedTree("nothing"), refuseApply, followOwner)
	errUndo := errors.New("the kernel keeps it")
	kernel.undo = func() error { return errUndo }

	err := s.ReloadConfig(t.Context(), startedTree(objectA, objectA))

	var incomplete *transaction.IncompleteRollbackError
	require.ErrorAs(t, err, &incomplete)
	require.ErrorContains(t, err, string(opMakeObject)+"-"+objectA)
	require.ErrorContains(t, err, errUndo.Error())
	require.Equal(t, []string{objectA}, kernel.objects())

	require.NoError(t, s.ReloadConfig(t.Context(), startedTree("nothing", objectA)))
	require.Equal(t, []string{objectA}, kernel.objects())
}

// VALIDATES: an undo that never answers ends at the deadline of the rollback. The reload
// returns with an incomplete rollback, and the transaction lock is free.
// PREVENTS: a lock held for ever, which refuses every later commit.
//
// MUTATION: wait in rollbackOne (executor.go) under a context with no deadline, and the reload
// does not return.
func TestReloadWhoseUndoHangsReturns(t *testing.T) {
	s, kernel := newStartedServer(t, startedTree("nothing"), refuseApply, followOwner)
	released := make(chan struct{})
	t.Cleanup(func() { close(released) })
	kernel.budget = 2
	kernel.undo = func() error {
		<-released
		return nil
	}

	reloaded := make(chan error, 1)
	go func() { reloaded <- s.ReloadConfig(context.Background(), startedTree(objectA, objectA)) }()

	select {
	case err := <-reloaded:
		var incomplete *transaction.IncompleteRollbackError
		require.ErrorAs(t, err, &incomplete)
	case <-time.After(time.Minute):
		t.Fatal("the reload did not return")
	}
	require.True(t, s.txLock.tryAcquire(), "the transaction lock is free")
	s.txLock.release()
}

// VALIDATES: a stop of the daemon while a reload that started a plugin applies its operations
// ends the reload as a shutdown, with no wait for an undo.
// PREVENTS: a stop held up by the undo of what the reload started.
//
// MUTATION: without the cancel in stopTransaction the reload does not return while the
// follower blocks.
func TestReloadThatStartedAPluginEndsAtAShutdown(t *testing.T) {
	s, kernel := newStartedServer(t, startedTree("nothing"), refuseNothing, followOwner)
	applying, released := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(released) })
	kernel.bind = func() {
		close(applying)
		<-released
	}

	reloaded := make(chan error, 1)
	go func() { reloaded <- s.ReloadConfig(context.Background(), startedTree(objectA, objectA)) }()
	select {
	case <-applying:
	case err := <-reloaded:
		t.Fatalf("the reload returned before the follower applied: %v", err)
	case <-time.After(time.Minute):
		t.Fatal("the follower did not apply")
	}

	s.stopTransaction(txShutdownGrace)

	select {
	case err := <-reloaded:
		require.ErrorIs(t, err, transaction.ErrShutdown)
	case <-time.After(10 * time.Second):
		t.Fatal("the reload did not return at the shutdown")
	}
}

// VALIDATES: a plugin that ran before the reload keeps its operations and its objects.
// PREVENTS: a change to the start of a plugin that reaches one the reload does not start.
//
// MUTATION: call configureOnRunning in Stage 2 whatever `running` holds, and the boot makes no
// object-a.
func TestReloadKeepsTheOperationsOfAPluginThatRanBefore(t *testing.T) {
	s, kernel := newStartedServer(t, startedTree("nothing", objectA), refuseNothing, objectOwner, followOwner)

	require.NoError(t, s.ReloadConfig(t.Context(), startedTree("nothing", objectA, objectB)))

	require.Equal(t, []string{"add " + objectA, string(opMakeObject) + "-" + objectB, "add " + objectB}, kernel.events())
	require.Equal(t, []string{objectA, objectB}, kernel.objects())
}

// VALIDATES: which plugins start on the running config: one whose operations a decomposer in
// Ze plans, and one that plans its own, which is how an external plugin takes part.
// PREVENTS: the old config given to a plugin that no operation brings to the candidate.
//
// MUTATION: without the test of OperationRestoreFilterInputs the owner of a filter starts on
// the running config. Without the one of DeferRoutingActivate a routing protocol does too.
func TestWhichStartedPluginRunsTheOldConfigFirst(t *testing.T) {
	isolateOperationRegistry(t)
	transaction.RestoreOperationRegistry(transaction.OperationRegistrySnapshot{})
	require.NoError(t, transaction.RegisterOperationDecomposer(objectRoot, (&objectKernel{}).decompose))
	makes := func(root string) []rpc.ConfigOperationDecl {
		return []rpc.ConfigOperationDecl{{Root: root, Operations: []rpc.ConfigOperationType{opMakeObject}}}
	}

	for name, tc := range map[string]struct {
		registration plugin.PluginRegistration
		want         bool
	}{
		"a decomposer in Ze plans for it": {
			registration: plugin.PluginRegistration{ConfigOperations: makes(objectRoot)}, want: true,
		},
		"it plans for itself": {
			registration: plugin.PluginRegistration{ConfigOperations: []rpc.ConfigOperationDecl{{Root: siblingRoot, Decompose: true}}},
			want:         true,
		},
		"nobody plans for its root": {
			registration: plugin.PluginRegistration{ConfigOperations: makes(siblingRoot)},
		},
		"it owns a filter of a planned root": {
			registration: plugin.PluginRegistration{ConfigOperations: transaction.FilterRestoreOperations(objectRoot)},
		},
		"it waits for its activation": {
			registration: plugin.PluginRegistration{ConfigOperations: makes(objectRoot), DeferRoutingActivate: true},
		},
		"it applies whole sections": {},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.want, startsOnRunning(&tc.registration))
		})
	}
}

// VALIDATES: the engine gives up on a plugin that never answers which operations it needs. The
// error names the plugin and its root, and the question carries the deadline.
// PREVENTS: a commit, or the undo of a rejected one, that holds the transaction lock for ever.
//
// MUTATION: wait with ctx in place of answerCtx in decomposeRoot and the plan does not return.
func TestPlanGivesUpOnAPluginThatDoesNotAnswer(t *testing.T) {
	gateway := newDecomposeTestGateway()
	var asked transaction.ConfigOperationDecomposeEvent
	gateway.SubscribeConfigEvent(transaction.EventOperationDecomposeFor(objectOwner), func(payload []byte) {
		assert.NoError(t, json.Unmarshal(payload, &asked))
	})
	plan := &operationPlan{gateway: gateway, txID: "tx-silent", budget: 20 * time.Millisecond}

	_, err := plan.decomposeRoot(t.Context(), objectOwner, nil, &operationPlace{entry: &config.RootEntry{Root: objectRoot}}, transaction.DecomposeRequest{Root: objectRoot})

	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.ErrorContains(t, err, objectOwner)
	require.ErrorContains(t, err, objectRoot)
	require.Positive(t, asked.DeadlineMS)
}
