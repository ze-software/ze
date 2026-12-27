//go:build ze_policyroute

// Design: docs/architecture/config/apply-ordering.md -- a decomposer that plans from further roots
// Related: reload_tx.go -- the planner under test
// Related: reload_compensation.go -- registeredOperationRoots
// Related: reload_iface_mixed_test.go -- the real interface decomposer

package server

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// What policy routing declares, spelled here because this package cannot reach it. A label
// that changes there fails these tests: the planner refuses an operation nobody declared.
const (
	policyRouteName        = "policy-routes"
	policyRouteRoot        = "policy/route"
	policyRouteHoldID      = "policy-routes-hold"
	policyRouteInstallID   = "policy-routes-install"
	policyRouteNetworkRoot = "network"
)

var policyRouteReads = []string{"policy", "interface", policyRouteNetworkRoot}

func policyRouteDecls() []rpc.ConfigOperationDecl {
	return []rpc.ConfigOperationDecl{{
		Root: policyRouteRoot, Operations: []rpc.ConfigOperationType{"hold-policy", "install-policy"},
	}}
}

// policyRouteMove is a commit that takes dum0, which a policy steers, from red to blue. It
// changes the network root alone, and dum1 keeps both instances in use.
func policyRouteMove() (running, candidate map[string]any) {
	tree := func(red, blue []any) map[string]any {
		return map[string]any{
			"interface": map[string]any{
				"backend": "test", "dummy": map[string]any{"dum0": map[string]any{}, "dum1": map[string]any{}, "dum2": map[string]any{}},
			},
			"policy": map[string]any{"route": map[string]any{"p": map[string]any{
				"interface": []any{"dum0"},
				"rule": map[string]any{"r": map[string]any{
					"when": map[string]any{"protocol": "tcp"}, "then": map[string]any{"table": "100", "accept": ""},
				}},
			}}},
			policyRouteNetworkRoot: map[string]any{"instance": map[string]any{
				"red":  map[string]any{"table": "1001", "interface": red},
				"blue": map[string]any{"table": "1002", "interface": blue},
			}},
		}
	}
	return tree([]any{"dum0", "dum1"}, []any{"dum2"}), tree([]any{"dum1"}, []any{"dum0", "dum2"})
}

// VALIDATES: spec-vrf-3-linux-instances AC-33 -- a reload that moves an interface of a policy
// goes through the planner of the engine with the decomposers of policy routing and of the
// interface component. The policy is held before the first operation of the interface
// component, and installed after the last.
// PREVENTS: a plan that is right with the two sides a unit test writes, and wrong or refused
// with those the planner reads out of the trees.
//
// MUTATION: without `network` in operationFurtherRoots of policy routing there are only the two
// operations of the interface component. The hold without its Target and its Produces comes
// after the first of those, because the planner then reads it as addressing.
func TestReloadHoldsAPolicyAroundTheMoveOfItsInterface(t *testing.T) {
	running, candidate := policyRouteMove()
	order := &orderRecorder{}
	plugins := []pluginDef{
		{
			name: "interface", roots: []string{"interface", policyRouteNetworkRoot}, reads: []string{policyRouteNetworkRoot}, order: order,
			configOps: []rpc.ConfigOperationDecl{{
				Root: "interface", Decompose: true,
				Operations: []rpc.ConfigOperationType{"place-interfaces", ifaceOpConfigure},
			}},
		},
		{
			name: policyRouteName, roots: append([]string{policyRouteRoot}, policyRouteReads...), reads: policyRouteReads,
			order: order, configOps: policyRouteDecls(),
		},
	}
	s := newTestReloadServer(t, &mockReloadReactor{tree: running}, plugins)
	require.NoError(t, s.ReloadConfig(t.Context(), candidate))

	applied := order.snapshot()
	require.Len(t, applied, 4, "the hold, the move, the rest of the interface section and the install")
	require.Equal(t, policyRouteHoldID, applied[0], "got %v", applied)
	require.Equal(t, ifaceIDConfigure, applied[2], "got %v", applied)
	require.Equal(t, policyRouteInstallID, applied[3], "got %v", applied)
}

// VALIDATES: spec-vrf-3-linux-instances AC-35 -- a reload that is rejected after its
// transaction committed undoes both operations of policy routing from their original
// journals, and the rollback is complete.
// PREVENTS: the reverse transaction asking the decomposer of policy routing again. Its plugin
// takes no part in the reverse, so the planner refused the answer, the rollback stayed
// incomplete, and each later reload tried it first and failed too.
//
// MUTATION: restoreReload with an empty map in place of registeredOperationRoots turns the
// finish red.
func TestReloadCompensationWithTheDeclarationOfPolicyRouting(t *testing.T) {
	isolateOperationRegistry(t)
	decompose, registered := transaction.OperationDecomposerFor(policyRouteRoot)
	require.True(t, registered, "policy routing is not in this test binary")
	further := transaction.OperationDecomposerFurtherRoots()[policyRouteRoot]
	// No other decomposer of the binary plans here: their plugins do not run.
	transaction.RestoreOperationRegistry(transaction.OperationRegistrySnapshot{})
	require.NoError(t, transaction.RegisterOperationDecomposer(policyRouteRoot, decompose, further...))
	snapshot := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snapshot) })

	running, candidate := policyRouteMove()
	s, _ := newLifecycleStartupServer(t)
	r := &removalRecoveryReactor{}
	r.tree = running
	s.reactor = r
	policy := startJournalOwner(t, s, journalOwner{
		Name: policyRouteName, Roots: []string{policyRouteRoot}, Reads: policyRouteReads, Operations: policyRouteDecls(),
	})
	applies := startSectionOwner(t, s, "networkowner", policyRouteNetworkRoot)

	ctx, finish := s.DeferReloadAcceptance(t.Context())
	require.NoError(t, s.ReloadConfig(ctx, candidate))
	require.Equal(t, int64(99), policy.value.Load(), "the operations were applied")
	require.Equal(t, int64(1), applies.Load())

	require.NoError(t, finish(false))
	require.Equal(t, int64(73), policy.value.Load(), "the original journals restore the policy")
	require.Equal(t, int64(2), applies.Load(), "the reverse transaction restored the network root")
	require.Equal(t, running, r.GetConfigTree())
}
