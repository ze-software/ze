// Design: docs/architecture/config/apply-ordering.md -- a decomposer that plans from further roots
// Related: reload_further_roots.go -- the sides under test
// Related: reload_tx.go -- the planner under test

package server

import (
	"context"
	"net"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The fixture roots. The reader decomposes its own root and names the further
// root; no engine code knows either. The reader's plugin has the name of its
// root, because startCompletionOwner uses one name for both.
const (
	readerRoot       = "further-reader"
	readerOwner      = readerRoot
	furtherRoot      = "further-read"
	furtherRootOwner = "furtherowner"
)

// decomposeLog keeps the requests one decomposer received. The planner calls a
// decomposer on the goroutine of the reload, so a test reads it after
// ReloadConfig returned.
type decomposeLog struct {
	requests []transaction.DecomposeRequest
}

func isolateOperationRegistry(t *testing.T) {
	t.Helper()
	saved := transaction.SnapshotOperationRegistry()
	t.Cleanup(func() { transaction.RestoreOperationRegistry(saved) })
}

// registerFurtherReader registers a decomposer for readerRoot that answers one
// operation each time it is asked, and logs the request.
func registerFurtherReader(t *testing.T, further ...string) *decomposeLog {
	t.Helper()
	log := &decomposeLog{}
	require.NoError(t, transaction.RegisterOperationDecomposer(readerRoot, func(_ context.Context, req transaction.DecomposeRequest) ([]transaction.ConfigOperation, error) {
		log.requests = append(log.requests, req)
		return []transaction.ConfigOperation{testPropertyOperation("reader-op", readerRoot, readerOwner)}, nil
	}, further...))
	return log
}

func testPropertyOperation(id, root, owner string) transaction.ConfigOperation {
	return transaction.ConfigOperation{
		ID: id, Root: root, Owner: owner,
		Type: testOpSetProperty, Verb: transaction.VerbModify,
		Target: transaction.ResourceRef{Kind: testResourceSysctl, Name: root},
	}
}

// decomposingPlugin is a plugin that owns root and declares its decomposition.
func decomposingPlugin(name, root string, labels ...rpc.ConfigOperationType) pluginDef {
	return pluginDef{
		name: name, roots: []string{root},
		configOps: []rpc.ConfigOperationDecl{{Root: root, Decompose: true, Operations: labels}},
	}
}

func valueRoot(value string) map[string]any { return map[string]any{"value": value} }

// TestPlannerAsksReaderOfChangedRoot commits a change of one root that another
// root's decomposer named as a further root.
//
// VALIDATES: the reader is asked once, with an empty diff of its own root, the
// two equal sides of that root and both sides of the further root; its
// operation is applied; its plugin gets no verify and no section apply; the
// owner of the changed root is verified and applied as before; a decomposer
// that named no further root is not asked.
// PREVENTS: a commit of the further root alone that the reader never plans.
func TestPlannerAsksReaderOfChangedRoot(t *testing.T) {
	isolateOperationRegistry(t)
	log := registerFurtherReader(t, furtherRoot)
	const otherRoot, otherOwner = "further-other", "furtherother"
	otherCalls := 0
	require.NoError(t, transaction.RegisterOperationDecomposer(otherRoot, func(context.Context, transaction.DecomposeRequest) ([]transaction.ConfigOperation, error) {
		otherCalls++
		return nil, nil
	}))

	oldTree := map[string]any{readerRoot: valueRoot("own"), otherRoot: valueRoot("own"), furtherRoot: valueRoot("old")}
	newTree := map[string]any{readerRoot: valueRoot("own"), otherRoot: valueRoot("own"), furtherRoot: valueRoot("new")}
	plugins := []pluginDef{
		{name: furtherRootOwner, roots: []string{furtherRoot}},
		decomposingPlugin(readerOwner, readerRoot, testOpSetProperty),
		decomposingPlugin(otherOwner, otherRoot, testOpSetProperty),
	}
	s := newTestReloadServer(t, &mockReloadReactor{tree: oldTree}, plugins)
	require.NoError(t, s.ReloadConfig(t.Context(), newTree))

	require.Len(t, log.requests, 1, "the reader is asked once")
	req := log.requests[0]
	assert.Equal(t, readerRoot, req.Root)
	assert.Equal(t, transaction.DiffSection{Root: readerRoot}, req.Diff, "its own root did not change")
	assert.JSONEq(t, `{"further-reader":{"value":"own"}}`, req.ActiveRoot)
	assert.Equal(t, req.ActiveRoot, req.CandidateRoot)
	assert.Equal(t, map[string]transaction.RootSides{furtherRoot: {
		Active:    `{"further-read":{"value":"old"}}`,
		Candidate: `{"further-read":{"value":"new"}}`,
	}}, req.Further)

	assert.Equal(t, 1, plugins[1].responder.getOperationApplyCalls(), "the reader's operation is applied")
	assert.Zero(t, plugins[1].responder.getVerifyCalls(), "a further root brings the reader no verify")
	assert.Zero(t, plugins[1].responder.getApplyCalls(), "and no section apply")
	assert.Equal(t, 1, plugins[0].responder.getVerifyCalls())
	assert.Equal(t, 1, plugins[0].responder.getApplyCalls())
	assert.Zero(t, otherCalls, "a decomposer that named no further root is left alone")
	assert.Zero(t, plugins[2].responder.getOperationApplyCalls())
}

// TestPlannerAsksReaderOnceWhenSeveralRootsChange changes the reader's own root
// and one of its two further roots in one commit.
//
// VALIDATES: one request, with the diff of the own root and the sides of both
// further roots, the unchanged one and the one no config holds included.
// PREVENTS: one request for each changed root, which applies the work twice.
func TestPlannerAsksReaderOnceWhenSeveralRootsChange(t *testing.T) {
	isolateOperationRegistry(t)
	const absentRoot = "further-absent"
	log := registerFurtherReader(t, furtherRoot, absentRoot)

	oldTree := map[string]any{readerRoot: valueRoot("old"), furtherRoot: valueRoot("old")}
	newTree := map[string]any{readerRoot: valueRoot("new"), furtherRoot: valueRoot("new")}
	plugins := []pluginDef{
		{name: furtherRootOwner, roots: []string{furtherRoot}},
		decomposingPlugin(readerOwner, readerRoot, testOpSetProperty),
	}
	s := newTestReloadServer(t, &mockReloadReactor{tree: oldTree}, plugins)
	require.NoError(t, s.ReloadConfig(t.Context(), newTree))

	require.Len(t, log.requests, 1, "the reader is asked once, however many of its roots changed")
	req := log.requests[0]
	assert.NotEmpty(t, req.Diff.Changed, "its own root changed")
	assert.Equal(t, map[string]transaction.RootSides{
		furtherRoot: {
			Active:    `{"further-read":{"value":"old"}}`,
			Candidate: `{"further-read":{"value":"new"}}`,
		},
		absentRoot: {Active: "{}", Candidate: "{}"},
	}, req.Further)
	assert.Equal(t, 1, plugins[1].responder.getOperationApplyCalls())
}

// TestPlannerGivesBothPassesTheFurtherSides has the reader move an address
// because of what a further root says, so the planner makes its second pass.
//
// VALIDATES: the second pass asks the reader again with the same further sides,
// so the disturbed set settles, and the binder of the address stops before the
// address leaves and starts after it arrives.
// PREVENTS: a second pass planned from less than the first, which refuses the
// commit with ErrDisturbanceUnsettled.
func TestPlannerGivesBothPassesTheFurtherSides(t *testing.T) {
	isolateOperationRegistry(t)
	const binderRoot, binderOwner = "further-binder", "furtherbinder"
	var requests []transaction.DecomposeRequest
	require.NoError(t, transaction.RegisterOperationDecomposer(readerRoot, func(_ context.Context, req transaction.DecomposeRequest) ([]transaction.ConfigOperation, error) {
		requests = append(requests, req)
		sides := req.Further[furtherRoot]
		if sides.Active == sides.Candidate {
			return nil, nil
		}
		return []transaction.ConfigOperation{
			testAddressOperation("addr-remove", readerRoot, readerOwner, testOpMoveAddressOff, transaction.VerbDestroy, "zt0"),
			testAddressOperation("addr-add", readerRoot, readerOwner, testOpMoveAddressOn, transaction.VerbCreate, "zt0"),
		}, nil
	}, furtherRoot))
	require.NoError(t, transaction.RegisterOperationDecomposer(binderRoot, func(_ context.Context, req transaction.DecomposeRequest) ([]transaction.ConfigOperation, error) {
		if !slices.Contains(req.DisturbedAddresses, testMovedAddress) {
			return nil, nil
		}
		return []transaction.ConfigOperation{
			testBinderOperation("binder-stop", binderRoot, binderOwner, testOpStopBinder, transaction.VerbDestroy),
			testBinderOperation("binder-start", binderRoot, binderOwner, testOpStartBinder, transaction.VerbCreate),
		}, nil
	}))

	oldTree := map[string]any{readerRoot: valueRoot("own"), binderRoot: valueRoot("own"), furtherRoot: valueRoot("old")}
	newTree := map[string]any{readerRoot: valueRoot("own"), binderRoot: valueRoot("own"), furtherRoot: valueRoot("new")}
	order := &orderRecorder{}
	plugins := []pluginDef{
		{name: furtherRootOwner, roots: []string{furtherRoot}},
		decomposingPlugin(readerOwner, readerRoot, testOpMoveAddressOff, testOpMoveAddressOn),
		decomposingPlugin(binderOwner, binderRoot, testOpStopBinder, testOpStartBinder),
	}
	plugins[1].order = order
	plugins[2].order = order
	s := newTestReloadServer(t, &mockReloadReactor{tree: oldTree}, plugins)
	require.NoError(t, s.ReloadConfig(t.Context(), newTree))

	require.Len(t, requests, 2, "one request in each pass")
	assert.Empty(t, requests[0].DisturbedAddresses)
	assert.Equal(t, []string{testMovedAddress}, requests[1].DisturbedAddresses)
	assert.Equal(t, requests[0].Further, requests[1].Further, "both passes plan from the same sides")
	assert.Equal(t, requests[0].Diff, requests[1].Diff)

	applied := order.snapshot()
	require.Len(t, applied, 4, "each operation is applied once; got %v", applied)
	assert.Less(t, slices.Index(applied, "binder-stop"), slices.Index(applied, "addr-remove"), "got %v", applied)
	assert.Less(t, slices.Index(applied, "addr-add"), slices.Index(applied, "binder-start"), "got %v", applied)
}

// TestPlannerLeavesReaderOfUnchangedRootAlone commits a change of a root the
// reader neither owns nor named.
//
// VALIDATES: a further root that did not change asks nobody.
// PREVENTS: a decomposer with further roots being asked at every commit.
func TestPlannerLeavesReaderOfUnchangedRootAlone(t *testing.T) {
	isolateOperationRegistry(t)
	log := registerFurtherReader(t, furtherRoot)
	const unrelatedRoot = "further-unrelated"

	oldTree := map[string]any{readerRoot: valueRoot("own"), furtherRoot: valueRoot("same"), unrelatedRoot: valueRoot("old")}
	newTree := map[string]any{readerRoot: valueRoot("own"), furtherRoot: valueRoot("same"), unrelatedRoot: valueRoot("new")}
	plugins := []pluginDef{
		{name: "unrelatedowner", roots: []string{unrelatedRoot}},
		decomposingPlugin(readerOwner, readerRoot, testOpSetProperty),
	}
	s := newTestReloadServer(t, &mockReloadReactor{tree: oldTree}, plugins)
	require.NoError(t, s.ReloadConfig(t.Context(), newTree))

	assert.Empty(t, log.requests)
	assert.Zero(t, plugins[1].responder.getOperationApplyCalls())
	assert.Equal(t, 1, plugins[0].responder.getApplyCalls(), "the commit itself was applied")
}

// TestReloadAsksReaderOfARootNobodyDeclares changes a further root no running
// plugin declares, so the reload finds no affected plugin of its own.
//
// VALIDATES: the reload still starts a transaction, and the reader plans it.
// PREVENTS: the reload taking its "no affected plugins" path, which stores the
// new config and applies nothing for the reader.
func TestReloadAsksReaderOfARootNobodyDeclares(t *testing.T) {
	isolateOperationRegistry(t)
	log := registerFurtherReader(t, furtherRoot)

	oldTree := map[string]any{readerRoot: valueRoot("own"), furtherRoot: valueRoot("old")}
	newTree := map[string]any{readerRoot: valueRoot("own"), furtherRoot: valueRoot("new")}
	plugins := []pluginDef{decomposingPlugin(readerOwner, readerRoot, testOpSetProperty)}
	s := newTestReloadServer(t, &mockReloadReactor{tree: oldTree}, plugins)
	require.NoError(t, s.ReloadConfig(t.Context(), newTree))

	assert.Len(t, log.requests, 1)
	assert.Equal(t, 1, plugins[0].responder.getOperationApplyCalls())
}

// TestPlannerRefusesReaderWhoseOwnerDoesNotRun has the reader answer an
// operation while the plugin that would apply it is not running.
//
// VALIDATES: the commit is refused, naming the plugin.
// PREVENTS: a planned operation that nobody applies, in a commit that succeeds.
func TestPlannerRefusesReaderWhoseOwnerDoesNotRun(t *testing.T) {
	isolateOperationRegistry(t)
	registerFurtherReader(t, furtherRoot)

	oldTree := map[string]any{furtherRoot: valueRoot("old")}
	newTree := map[string]any{furtherRoot: valueRoot("new")}
	plugins := []pluginDef{{name: furtherRootOwner, roots: []string{furtherRoot}}}
	s := newTestReloadServer(t, &mockReloadReactor{tree: oldTree}, plugins)
	err := s.ReloadConfig(t.Context(), newTree)
	require.ErrorContains(t, err, "plugin "+readerOwner+" does not declare config operation")
	assert.Zero(t, plugins[0].responder.getApplyCalls(), "nothing of the commit is applied")
}

// startSectionOwner starts a plugin that applies root as a whole section, and counts how often.
func startSectionOwner(t *testing.T, s *Server, name, root string) *atomic.Int64 {
	t.Helper()
	applies := &atomic.Int64{}
	require.NoError(t, registry.Register(registry.Registration{
		Name: name, Description: "owner of the further root",
		CLIHandler: func([]string) int { return 0 },
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(name, conn)
			p.OnConfigure(func([]sdk.ConfigSection) error { return nil })
			p.OnConfigVerify(func([]sdk.ConfigSection) error { return nil })
			p.OnConfigApply(func([]sdk.ConfigDiffSection) error {
				applies.Add(1)
				return nil
			})
			defer func() { _ = p.Close() }() // Teardown: Run's result is what the fixture reports.
			if err := p.Run(s.Context(), &sdk.Registration{WantsConfig: []string{root}}); err != nil {
				return 1
			}
			return 0
		},
	}))
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{{Name: name, Internal: true, Encoder: plugin.EncodingJSON}}))
	return applies
}

// TestReloadCompensationAsksNoRetainedReader rejects a whole reload after the
// reader's operation committed because of a further root.
//
// VALIDATES: the reader's original journal undoes its work, the reverse
// transaction restores the changed root through its owner, and the reader is
// not asked to plan that reverse, although its further root changes back. That
// holds for a reader that joins every transaction because it declares Decompose,
// and for one that takes part because it reads the further root.
// PREVENTS: the reverse planning new work for an owner whose journal already
// restored it. The owner takes no part in the reverse, so the planner refuses that
// work, and the rollback stays incomplete for good.
//
// MUTATION: restoreReload with an empty map in place of registeredOperationRoots turns
// "it reads the further root" red. Without its look at Decompose the other case stays green,
// because the decomposer of both is registered.
func TestReloadCompensationAsksNoRetainedReader(t *testing.T) {
	for _, test := range []struct {
		name      string
		decompose bool
		reads     []string
	}{
		{"it declares Decompose", true, nil},
		{"it reads the further root", false, []string{furtherRoot}},
	} {
		t.Run(test.name, func(t *testing.T) {
			isolateOperationRegistry(t)
			log := registerFurtherReader(t, furtherRoot)
			snapshot := registry.Snapshot()
			registry.Reset()
			t.Cleanup(func() { registry.Restore(snapshot) })

			oldTree := map[string]any{readerRoot: valueRoot("own"), furtherRoot: valueRoot("old")}
			newTree := map[string]any{readerRoot: valueRoot("own"), furtherRoot: valueRoot("new")}
			s, _ := newLifecycleStartupServer(t)
			r := &removalRecoveryReactor{}
			r.tree = oldTree
			s.reactor = r
			reader := startJournalOwner(t, s, journalOwner{
				Name: readerOwner, Roots: []string{readerRoot}, Reads: test.reads,
				Operations: []sdk.ConfigOperationDecl{{
					Root: readerRoot, Decompose: test.decompose, Operations: []sdk.ConfigOperationType{testOpSetProperty},
				}},
			})
			applies := startSectionOwner(t, s, furtherRootOwner, furtherRoot)

			ctx, finish := s.DeferReloadAcceptance(t.Context())
			require.NoError(t, s.ReloadConfig(ctx, newTree))
			require.Len(t, log.requests, 1)
			require.Equal(t, int64(99), reader.value.Load(), "the reader's operation was applied")
			require.Equal(t, int64(1), applies.Load())

			require.NoError(t, finish(false))
			require.Equal(t, int64(73), reader.value.Load(), "the original journal restores the reader")
			require.Equal(t, int64(2), applies.Load(), "the reverse transaction ran and restored the further root")
			require.Len(t, log.requests, 1, "the reverse does not ask a reader whose journal is retained")
			require.Equal(t, int64(1), reader.commits.Load())
			require.Equal(t, oldTree, r.GetConfigTree())
		})
	}
}

// TestReloadPlansAFurtherRootNobodyTakesPartIn changes a further root while no plugin runs at
// all, so no transaction starts.
//
// VALIDATES: the commit is refused as it is when an unrelated plugin takes part. A reader that
// answers no operation does not stop it.
// PREVENTS: a commit whose outcome depends on a plugin that has nothing to do with it.
//
// MUTATION: drop planWithoutParticipants from reloadConfig, and the first commit succeeds.
func TestReloadPlansAFurtherRootNobodyTakesPartIn(t *testing.T) {
	oldTree := map[string]any{furtherRoot: valueRoot("old")}
	newTree := map[string]any{furtherRoot: valueRoot("new")}

	t.Run("the reader has an operation", func(t *testing.T) {
		isolateOperationRegistry(t)
		registerFurtherReader(t, furtherRoot)
		s := newTestReloadServer(t, &mockReloadReactor{tree: oldTree}, nil)
		require.ErrorContains(t, s.ReloadConfig(t.Context(), newTree),
			"plugin "+readerOwner+" does not declare config operation")
	})
	t.Run("the reader has none", func(t *testing.T) {
		isolateOperationRegistry(t)
		asked := 0
		require.NoError(t, transaction.RegisterOperationDecomposer(readerRoot, func(context.Context, transaction.DecomposeRequest) ([]transaction.ConfigOperation, error) {
			asked++
			return nil, nil
		}, furtherRoot))
		s := newTestReloadServer(t, &mockReloadReactor{tree: oldTree}, nil)
		require.NoError(t, s.ReloadConfig(t.Context(), newTree))
		assert.Equal(t, 1, asked)
	})
}
