package server

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/transaction"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestBuildPreTeardownRetireOpsAndGuards(t *testing.T) {
	t.Run("BuildsNodePerOptedInParticipant", func(t *testing.T) {
		// VALIDATES: buildPreTeardownRetireOps synthesizes one SectionRetireNode
		// per non-decomposed, non-ActivateOnly participant declaring
		// OperationSectionRetire, encoding running Table and Interfaces.
		// PREVENTS: Decomposed owners or ActivateOnly protocols receiving
		// coarse retire nodes, or dropped old TableIDs on retire.
		participants := []transaction.Participant{
			{
				Name: "ospf",
				ConfigOperations: []transaction.ConfigOperationDecl{
					{Root: "ospf", Operations: []rpc.ConfigOperationType{transaction.OperationSectionRetire}},
				},
			},
			{
				Name: "bgp",
				ConfigOperations: []transaction.ConfigOperationDecl{
					{Root: "bgp", Decompose: true, Operations: []rpc.ConfigOperationType{"remove-bgp-instance", transaction.OperationSectionRetire}},
				},
			},
			{
				Name:         "isis",
				ActivateOnly: true,
				ConfigOperations: []transaction.ConfigOperationDecl{
					{Root: "isis", Operations: []rpc.ConfigOperationType{transaction.OperationSectionRetire}},
				},
			},
			{
				Name: "firewall",
			},
		}
		removed := []networkinstance.Instance{
			{Name: "blue", TableID: 1001, Interfaces: []string{"eth1"}},
		}

		ops, err := buildPreTeardownRetireOps(participants, removed)
		require.NoError(t, err)
		require.Len(t, ops, 1)
		assert.Equal(t, "section-retire-ospf", ops[0].ID)
		assert.Equal(t, "ospf", ops[0].Owner)
		assert.Equal(t, transaction.OperationSectionRetire, ops[0].Type)
		assert.Equal(t, transaction.VerbDestroy, ops[0].Verb)
		assert.Equal(t, transaction.ResourceNetworkInstance, ops[0].Target.Kind)

		var got []rpc.ConfigDiffSection
		require.NoError(t, json.Unmarshal(ops[0].Params.Config, &got))
		assert.Equal(t, []rpc.ConfigDiffSection{{
			Root:            "ospf",
			NetworkInstance: "blue",
			Table:           1001,
			Interfaces:      []string{"eth1"},
			Removed:         "{}",
		}}, got)
	})

	t.Run("ValidateRejectsPluginEmittedSectionRetire", func(t *testing.T) {
		// VALIDATES: validateOperationDeclarations refuses plugin-emitted
		// OperationSectionRetire even when declared in Stage 1.
		// PREVENTS: A plugin hijacking core-synthesized pre-teardown nodes.
		participants := []transaction.Participant{{
			Name: "ospf",
			ConfigOperations: []transaction.ConfigOperationDecl{{
				Root:       "ospf",
				Decompose:  true,
				Operations: []rpc.ConfigOperationType{transaction.OperationSectionRetire},
			}},
		}}
		ops := []transaction.ConfigOperation{{
			ID:     "fake-retire",
			Owner:  "ospf",
			Root:   "ospf",
			Type:   transaction.OperationSectionRetire,
			Verb:   transaction.VerbDestroy,
			Target: transaction.ResourceRef{Kind: transaction.ResourceNetworkInstance, Name: "blue"},
		}}
		err := validateOperationDeclarations(participants, ops)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "reserved type")
	})

	t.Run("StartsOnRunningIgnoresSectionRetire", func(t *testing.T) {
		// VALIDATES: startsOnRunning returns false when a participant declares
		// only OperationSectionRetire without Decompose.
		// PREVENTS: Newly started coarse plugins running stale running config
		// instead of candidate config at Stage 2.
		reg := &plugin.PluginRegistration{
			Name: "ospf-test",
			ConfigOperations: []rpc.ConfigOperationDecl{{
				Root:       "ospf",
				Operations: []rpc.ConfigOperationType{transaction.OperationSectionRetire},
			}},
		}
		assert.False(t, startsOnRunning(reg))
	})
}

func TestReloadPreTeardownOrderingVerifyRefusalAndRollback(t *testing.T) {
	isolateOperationRegistry(t)
	transaction.RestoreOperationRegistry(transaction.OperationRegistrySnapshot{})
	regSnapshot := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(regSnapshot) })

	t.Run("VerifyFailureNeverRunsPreTeardownHook", func(t *testing.T) {
		// VALIDATES: Server.ReloadConfigWithSelection does not execute
		// PreTeardownHook when Zone 1 Verify fails.
		// PREVENTS: Instance drain or listener shutdown before candidate
		// validation passes.
		oldTree := map[string]any{
			"network": map[string]any{
				"instance": map[string]any{
					"blue": map[string]any{"table": "1001"},
				},
			},
			"ospf": map[string]any{"area": "0"},
		}
		newTree := map[string]any{
			"ospf": map[string]any{"area": "1"},
		}
		reactor := &mockReloadReactor{tree: oldTree}
		plugins := []pluginDef{{
			name:  "ospf",
			roots: []string{"ospf"},
			verifyResp: &rpc.ConfigVerifyOutput{
				Status: rpc.StatusError,
				Error:  "invalid area",
			},
		}}
		s := newTestReloadServer(t, reactor, plugins)

		var hookCalled bool
		ctx := WithPreTeardownHook(context.Background(), func(context.Context) (func(context.Context) error, error) {
			hookCalled = true
			return func(context.Context) error { return nil }, nil
		})
		err := s.ReloadConfig(ctx, newTree)
		require.Error(t, err)
		assert.False(t, hookCalled)
	})

	t.Run("PreTeardownAndSectionRetireRunBeforeZone2AndRestoreOnOuterAbort", func(t *testing.T) {
		// VALIDATES: Removing a named instance executes PreTeardownHook before
		// Zone 2 decomposed operations, runs SectionRetireNode before Zone 2 and
		// keeps SectionApplyNode after Zone 2, and DeferReloadAcceptance(false)
		// triggers PreTeardownUndo once.
		// PREVENTS: Zone 2 deleting VRFs before route/state retirement or
		// leaking closed instance listeners on outer reload rejection.
		oldTree := map[string]any{
			"network": map[string]any{
				"instance": map[string]any{
					"blue": map[string]any{"table": "1001"},
				},
			},
			"pretd-iface": map[string]any{"eth0": map[string]any{"mtu": "1500"}},
			"pretd-proto": map[string]any{"area": "0"},
		}
		newTree := map[string]any{
			"pretd-iface": map[string]any{"eth0": map[string]any{"mtu": "1400"}},
			"pretd-proto": map[string]any{"area": "1"},
		}
		order := &orderRecorder{}
		reactor := &mockReloadReactor{tree: oldTree}
		plugins := []pluginDef{
			{
				name:  "pretd-iface",
				roots: []string{"pretd-iface"},
				order: order,
				configOps: []rpc.ConfigOperationDecl{{
					Root:       "pretd-iface",
					Decompose:  true,
					Operations: []rpc.ConfigOperationType{"place-interfaces"},
				}},
			},
			{
				name:  "pretd-proto",
				roots: []string{"pretd-proto"},
				order: order,
				configOps: []rpc.ConfigOperationDecl{{
					Root:       "pretd-proto",
					Operations: []rpc.ConfigOperationType{transaction.OperationSectionRetire},
				}},
			},
		}
		s := newTestReloadServer(t, reactor, plugins)
		plugins[0].responder.mu.Lock()
		plugins[0].responder.opDecomposeResp = &rpc.ConfigOperationDecomposeOutput{
			Status: rpc.StatusOK,
			Operations: []transaction.ConfigOperation{{
				ID:     "iface-place",
				Owner:  "pretd-iface",
				Root:   "pretd-iface",
				Type:   "place-interfaces",
				Verb:   transaction.VerbModify,
				Target: transaction.ResourceRef{Kind: transaction.ResourceInterface, Name: "eth0"},
			}},
		}
		plugins[0].responder.mu.Unlock()

		var undoCalls int
		scopeCtx, finish := s.DeferReloadAcceptance(context.Background())
		var scopeCommitted bool
		defer func() {
			if !scopeCommitted {
				_ = finish(false)
			}
		}()

		ctx, cancel := context.WithTimeout(scopeCtx, 5*time.Second)
		defer cancel()
		ctx = WithPreTeardownHook(ctx, func(context.Context) (func(context.Context) error, error) {
			order.record("pre-teardown-hook")
			return func(context.Context) error {
				undoCalls++
				order.record("pre-teardown-undo")
				return nil
			}, nil
		})

		require.NoError(t, s.ReloadConfig(ctx, newTree))

		// Verify strict order: pre-teardown-hook -> section-retire-pretd-proto -> iface-place -> pretd-proto (section-apply).
		assert.Equal(t, []string{
			"pre-teardown-hook",
			"section-retire-pretd-proto",
			"iface-place",
			"pretd-proto",
		}, order.snapshot())

		// Verify section-retire payload carried old TableID=1001.
		plugins[1].responder.mu.Lock()
		retireIn := plugins[1].responder.opApplyInput
		plugins[1].responder.mu.Unlock()
		var retireSections []rpc.ConfigDiffSection
		require.NoError(t, json.Unmarshal(retireIn.Operation.Params.Config, &retireSections))
		assert.Equal(t, []rpc.ConfigDiffSection{{
			Root:            "pretd-proto",
			NetworkInstance: "blue",
			Table:           1001,
			Removed:         "{}",
		}}, retireSections)

		// Reject outer reload scope (e.g. post-tx listener/promotion failure):
		// finish(false) restores before config and runs preTeardownUndo once.
		scopeCommitted = true
		require.NoError(t, finish(false))
		assert.Equal(t, 1, undoCalls)
		assert.NoError(t, s.RunPendingPreTeardownUndo(scopeCtx))
		assert.Equal(t, 1, undoCalls, "preTeardownUndo must remain idempotent")
	})

	t.Run("RedistributeRetirePrecedesDecomposedPeerRemovalAndStaticRetire", func(t *testing.T) {
		// VALIDATES: redistribute-orchestrator's SectionRetireNode is placed ahead
		// of decomposed peer-removal nodes and other SectionRetireNodes so
		// kahnSort runs it first in phaseStopBinder.
		// PREVENTS: Static/OSPF teardown firing redistribution withdrawals
		// against VRF peers that BGP has already removed.
		oldTree := map[string]any{
			"network": map[string]any{
				"instance": map[string]any{
					"blue": map[string]any{"table": "1001"},
				},
			},
			"bgp":    map[string]any{"asn": "65000"},
			"static": map[string]any{"route": "10.0.0.0/8"},
		}
		newTree := map[string]any{}
		order := &orderRecorder{}
		reactor := &mockReloadReactor{tree: oldTree}
		plugins := []pluginDef{
			{
				name:  "bgp",
				roots: []string{"bgp"},
				order: order,
				configOps: []rpc.ConfigOperationDecl{{
					Root:       "bgp",
					Decompose:  true,
					Operations: []rpc.ConfigOperationType{"remove-peer"},
				}},
			},
			{
				name:  "static",
				roots: []string{"static"},
				order: order,
				configOps: []rpc.ConfigOperationDecl{{
					Root:       "static",
					Operations: []rpc.ConfigOperationType{transaction.OperationSectionRetire},
				}},
			},
			{
				name:  "redistribute-orchestrator",
				roots: []string{"network/instance/*/redistribute"},
				order: order,
				configOps: []rpc.ConfigOperationDecl{{
					Root:       "network/instance/*/redistribute",
					Operations: []rpc.ConfigOperationType{transaction.OperationSectionRetire},
				}},
			},
		}
		s := newTestReloadServer(t, reactor, plugins)
		plugins[0].responder.mu.Lock()
		plugins[0].responder.opDecomposeResp = &rpc.ConfigOperationDecomposeOutput{
			Status: rpc.StatusOK,
			Operations: []transaction.ConfigOperation{{
				ID:     "remove-peer-blue",
				Owner:  "bgp",
				Root:   "bgp",
				Type:   "remove-peer",
				Verb:   transaction.VerbDestroy,
				Target: transaction.ResourceRef{Kind: transaction.ResourcePeer, Name: "198.51.100.2"},
			}},
		}
		plugins[0].responder.mu.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, s.ReloadConfig(ctx, newTree))

		snap := order.snapshot()
		require.Equal(t, []string{
			"section-retire-redistribute-orchestrator",
			"remove-peer-blue",
			"section-retire-static",
			"static",
		}, snap)
	})
}
