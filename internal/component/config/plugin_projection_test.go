// Design: docs/architecture/config/yang-config-design.md -- external reference projections.
// Related: plugin_verify.go -- endpoint section and diff builders.

package config_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	_ "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/test/yangtest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func endpointPlan(t *testing.T) *yang.ProjectionPlan {
	t.Helper()
	modules, err := yangtest.ExternalModules(map[string]string{
		"example-access-conf.yang": `module example-access-conf {
			namespace "urn:example:access";
			prefix access;
			import ze-policy-conf { prefix policy; }
			container access { leaf from { type policy:address-member; } }
		}`,
	})
	require.NoError(t, err)
	schema, err := config.JoinExternalModules(modules)
	require.NoError(t, err)
	plan, err := yang.NewProjectionPlan(schema, []string{"example-access-conf"}, []string{"access"})
	require.NoError(t, err)
	return plan
}

func endpointSnapshot(prefix string) map[string]any {
	return map[string]any{
		"access": map[string]any{"from": "@noc"},
		"policy": map[string]any{"address-group": map[string]any{
			"noc": map[string]any{"cidr": []string{prefix}},
		}},
	}
}

// VALIDATES: A requested section carries only its own data and the host answer.
// PREVENTS: Delivery of the raw dependency or rewriting the original reference.
func TestEndpointSectionProjection(t *testing.T) {
	plan := endpointPlan(t)
	snapshot := endpointSnapshot("192.0.2.7/32")
	sections, err := config.BuildEndpointSections(plan, nil, snapshot, []string{"access"})
	require.NoError(t, err)
	require.Len(t, sections, 1)
	require.JSONEq(t, `{"access":{"from":"@noc"}}`, sections[0].Data)
	require.Contains(t, sections[0].Resolved, "192.0.2.7/32")
	require.Contains(t, sections[0].Resolved, `"token":"@noc"`)
	plain, err := config.BuildEndpointSections(nil, nil, snapshot, []string{"access"})
	require.NoError(t, err)
	require.Equal(t, []rpc.ConfigSection{{Root: "access", Data: sections[0].Data}}, plain)
}

// VALIDATES: Removal clears both data and answers. Initial absence sends nothing.
// PREVENTS: Carrying the last answer across removal of a section.
func TestEndpointSectionRemoval(t *testing.T) {
	plan := endpointPlan(t)
	roots := []string{"access"}
	old := endpointSnapshot("192.0.2.7/32")
	empty := map[string]any{}
	initial, err := config.BuildEndpointSections(plan, nil, empty, roots)
	require.NoError(t, err)
	require.Empty(t, initial)
	removed, err := config.BuildEndpointSections(plan, old, empty, roots)
	require.NoError(t, err)
	require.Equal(t, []rpc.ConfigSection{{Root: "access", Data: "{}", Resolved: "[]"}}, removed)
	diffs, err := config.BuildEndpointDiffs(plan, old, empty, roots, []rpc.ConfigDiffSection{{Root: "access", Removed: "old"}})
	require.NoError(t, err)
	require.Equal(t, []rpc.ConfigDiffSection{{Root: "access", Removed: "old", Resolved: "[]"}}, diffs)
}

// VALIDATES: Each direction uses its own snapshot even for a group-only change.
// PREVENTS: Undo with the new addresses or an unnecessary callback for unrelated edits.
func TestEndpointDiffProjection(t *testing.T) {
	plan := endpointPlan(t)
	old := endpointSnapshot("192.0.2.7/32")
	next := endpointSnapshot("2001:db8::/64")
	roots := []string{"access"}
	forward, err := config.BuildEndpointDiffs(plan, old, next, roots, nil)
	require.NoError(t, err)
	require.Len(t, forward, 1)
	require.Equal(t, "access", forward[0].Root)
	require.Contains(t, forward[0].Resolved, "2001:db8::/64")
	reverse, err := config.BuildEndpointDiffs(plan, next, old, roots, nil)
	require.NoError(t, err)
	require.Len(t, reverse, 1)
	require.Contains(t, reverse[0].Resolved, "192.0.2.7/32")
	unrelated := endpointSnapshot("192.0.2.7/32")
	policy, ok := unrelated["policy"].(map[string]any)
	require.True(t, ok)
	policy["other"] = "unrelated"
	unchanged, err := config.BuildEndpointDiffs(plan, old, unrelated, roots, nil)
	require.NoError(t, err)
	require.Empty(t, unchanged)
}

// VALIDATES: A changed answer and a raw diff for the same root travel together.
// PREVENTS: Double apply, loss of raw changes or mutation of other participants' input.
func TestEndpointDiffMerge(t *testing.T) {
	plan := endpointPlan(t)
	old := endpointSnapshot("192.0.2.7/32")
	next := endpointSnapshot("2001:db8::/64")
	ordinary := []rpc.ConfigDiffSection{{Root: "other", Added: "raw"}, {Root: "access", Changed: "raw"}}
	roots := []string{"access", "other", "access"}
	for _, raw := range [][]rpc.ConfigDiffSection{ordinary, ordinary[:1]} {
		diffs, err := config.BuildEndpointDiffs(plan, old, next, roots, raw)
		require.NoError(t, err)
		require.Len(t, diffs, 2)
		require.Equal(t, ordinary[0], diffs[0])
		require.Equal(t, "access", diffs[1].Root)
		require.Contains(t, diffs[1].Resolved, "2001:db8::/64")
		require.Empty(t, ordinary[1].Resolved)
		if len(raw) == 2 {
			require.Equal(t, "raw", diffs[1].Changed)
		}
	}
}

// VALIDATES: An unknown group and a malformed dependency stop delivery.
// PREVENTS: Sending a prefix of the requested sections or a raw-only diff on error.
func TestEndpointProjectionRefusal(t *testing.T) {
	plan := endpointPlan(t)
	old := endpointSnapshot("192.0.2.7/32")
	roots := []string{"other", "access"}
	for _, dependency := range []any{map[string]any{}, "broken"} {
		next := map[string]any{"other": "data", "access": old["access"], "policy": dependency}
		sections, err := config.BuildEndpointSections(plan, old, next, roots)
		require.Error(t, err)
		require.Nil(t, sections)
		diffs, err := config.BuildEndpointDiffs(plan, old, next, roots, []rpc.ConfigDiffSection{{Root: "other", Added: "raw"}})
		require.Error(t, err)
		require.Nil(t, diffs)
	}
}
