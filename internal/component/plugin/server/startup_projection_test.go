// Design: docs/architecture/api/process-protocol.md -- Stage 2 section delivery.
// Related: restore_reload.go -- the same endpoint contract during restore.

package server

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	_ "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const startupProjectedRoot = "test-guard"

func startupProjectionSchema(t *testing.T, owner string) *yang.Resolved {
	t.Helper()
	joined, err := config.JoinExternalModules([]yang.ExternalModule{{
		Plugin: owner, Module: "test-guard-conf", Namespace: "urn:test:guard",
		Text: `module test-guard-conf {
			namespace "urn:test:guard";
			prefix guard;
			import ze-policy-conf { prefix policy; }
			container test-guard { leaf allow { type policy:address-member; } }
		}`,
	}})
	require.NoError(t, err)
	schema, err := joined.WithProjections(map[string][]string{owner: {startupProjectedRoot}})
	require.NoError(t, err)
	return schema
}

// VALIDATES: A configure scope keeps its endpoint schema until the callback returns.
// PREVENTS: Rebuilding a section without the held projections or sending an unresolved name.
func TestConfigureHeldProjection(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	s, proc, mux := newStage2Server(t, ctx)
	proc.SetRegistration(&plugin.PluginRegistration{WantsConfigRoots: []string{startupProjectedRoot}})
	selected := configureConfig{
		schema: startupProjectionSchema(t, proc.Name()),
		tree:   map[string]any{startupProjectedRoot: map[string]any{"allow": "@missing"}},
	}
	procs := []*process.Process{proc}
	require.NoError(t, s.bindConfigureConfig(procs, selected))
	defer s.clearConfigureConfig(procs)
	err := s.deliverConfigRPC(ctx, proc)
	require.ErrorContains(t, err, "@missing")
	select {
	case req := <-mux.Requests():
		t.Fatalf("unexpected configure after unresolved reference: %v", req)
	default:
	}
}

// VALIDATES: Restore operations include the candidate projection even on deletion.
// PREVENTS: Reusing a projection from a different endpoint or the active tree.
func TestRestoreOperationProjection(t *testing.T) {
	const owner = "guard"
	schema := startupProjectionSchema(t, owner)
	r := serverFilterRestore{
		plan:      FilterRestorePlan{OwnerRoots: map[string]string{owner: startupProjectedRoot}},
		candidate: map[string]any{startupProjectedRoot: map[string]any{"allow": "192.0.2.7/32"}},
	}
	for _, want := range []string{"192.0.2.7/32", "[]"} {
		operations, err := r.operations(schema)
		require.NoError(t, err)
		require.Len(t, operations, 1)
		var sections []rpc.ConfigSection
		require.NoError(t, json.Unmarshal(operations[0].Params.Config, &sections))
		require.Len(t, sections, 1)
		if want == "[]" {
			require.Equal(t, want, sections[0].Resolved)
			require.Equal(t, "{}", sections[0].Data)
		} else {
			require.Contains(t, sections[0].Resolved, want)
		}
		r.candidate = nil
	}
}
