// Design: docs/architecture/config/yang-config-design.md -- external reference projections.
// Related: projection.go -- callbacks and paths belong to one schema generation.

package yang

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func fixtureProjection(t *testing.T, schema *Resolved, source ProjectionSource) *ProjectionPlan {
	t.Helper()
	const name = "probe-paint"
	previous, found := projectionSources[name]
	t.Cleanup(func() {
		if found {
			projectionSources[name] = previous
			return
		}
		delete(projectionSources, name)
	})
	projectionSources[name] = projectionSource{read: "colors", resolve: source}
	plan, err := NewProjectionPlan(schema, []string{"ze-typed-probe-conf"}, []string{"probe"})
	require.NoError(t, err)
	return plan
}

// VALIDATES: An active plan retains its original schema and resolver.
// PREVENTS: A replacement changing the answer used for rollback.
func TestProjectionPlanGeneration(t *testing.T) {
	schema, err := compileTypedProbe(t, typedProbeModule)
	require.NoError(t, err)
	active := fixtureProjection(t, schema, func(map[string]any, string, ReferenceContext) ([]ProjectionAnswer, error) {
		return []ProjectionAnswer{{Kind: "original"}}, nil
	})
	changed, err := compileTypedProbe(t, strings.Replace(typedProbeModule, "enum any", "enum blue", 1))
	require.NoError(t, err)
	replacement := fixtureProjection(t, changed, func(map[string]any, string, ReferenceContext) ([]ProjectionAnswer, error) {
		return []ProjectionAnswer{{Kind: "new"}}, nil
	})
	root := map[string]any{"probe": map[string]any{"choice": "blue"}}
	answer, err := replacement.Project("probe", root)
	require.NoError(t, err)
	require.Equal(t, "[]", answer)
	answer, err = active.Project("probe", root)
	require.NoError(t, err)
	require.Contains(t, answer, `"kind":"original"`)
}

// VALIDATES: Each selected token needs a corresponding typed answer.
// PREVENTS: Interpreting a broken resolver as removal of a restriction.
func TestProjectionPlanMalformedAnswer(t *testing.T) {
	schema, err := compileTypedProbe(t, typedProbeModule)
	require.NoError(t, err)
	for _, answers := range [][]ProjectionAnswer{nil, {{}}} {
		plan := fixtureProjection(t, schema, func(map[string]any, string, ReferenceContext) ([]ProjectionAnswer, error) {
			return answers, nil
		})
		answer, err := plan.Project("probe", map[string]any{"probe": map[string]any{"shade": "blue"}})
		require.ErrorContains(t, err, "shade")
		require.Empty(t, answer)
	}
}

// VALIDATES: Every delivered value retains its original index.
// PREVENTS: A malformed token disappearing and shifting all subsequent answers.
func TestProjectionPlanMalformedToken(t *testing.T) {
	schema, err := compileTypedProbe(t, typedProbeModule)
	require.NoError(t, err)
	plan := fixtureProjection(t, schema, func(map[string]any, string, ReferenceContext) ([]ProjectionAnswer, error) {
		return []ProjectionAnswer{{Kind: "selected"}}, nil
	})
	root := map[string]any{"probe": map[string]any{"choice": []any{42, "blue"}}}
	answer, err := plan.Project("probe", root)
	require.ErrorContains(t, err, "choice")
	require.Empty(t, answer)
}

// VALIDATES: A projection contains canonical prefixes of the specified family.
// PREVENTS: Serializing a malformed answer as an empty or misleading restriction.
func TestProjectionPlanMalformedPrefix(t *testing.T) {
	schema, err := compileTypedProbe(t, typedProbeModule)
	require.NoError(t, err)
	for _, bad := range []ProjectionAnswer{
		{IPv4: []netip.Prefix{{}}},
		{IPv4: []netip.Prefix{netip.MustParsePrefix("192.0.2.1/24")}},
		{IPv4: []netip.Prefix{netip.MustParsePrefix("2001:db8::/64")}},
		{IPv6: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}},
	} {
		bad.Kind = "selected"
		plan := fixtureProjection(t, schema, func(map[string]any, string, ReferenceContext) ([]ProjectionAnswer, error) {
			return []ProjectionAnswer{bad}, nil
		})
		answer, err := plan.Project("probe", map[string]any{"probe": map[string]any{"shade": "blue"}})
		require.ErrorContains(t, err, "shade")
		require.Empty(t, answer)
	}
}
