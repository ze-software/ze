// Design: docs/architecture/config/yang-config-design.md -- external reference projections.
// Related: projection.go -- matchProjectionRoot and neededProjectionRoot, the producers under test

package yang

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

const instanceBaseProjectionModule = `module acme-instance-base-conf {
	namespace "urn:acme:instance:base";
	prefix base;
	container network {
		list instance {
			key "name";
			leaf name { type string; }
		}
	}
}`

const instanceBlockProjectionModule = `module acme-instance-guard-conf {
	namespace "urn:acme:instance:guard";
	prefix guard;
	import ze-extensions { prefix ze; }
	import acme-instance-base-conf { prefix base; }
	typedef paint-member {
		type string;
		ze:reference "probe-paint";
	}
	augment "/base:network/base:instance" {
		container guard {
			leaf allow { type paint-member; }
		}
	}
}`

// VALIDATES: a reference in the block of a network instance belongs to the root
// that crosses the list of instances, and is resolved. A plugin that did not ask
// for that root is refused, with the root it needs.
// PREVENTS: a reference in an instance that ze leaves out without a word, and a
// plugin told to ask for the blocks of every feature.
// MUTATION: compare with path.addressablePath alone in matchProjectionRoot and
// the plan is refused. Remove the instanceBlockRoot call from
// neededProjectionRoot and the refusal names "network/instance".
func TestProjectionPlanInNetworkInstance(t *testing.T) {
	const (
		module = "acme-instance-guard-conf"
		root   = "network/instance/*/guard"
	)
	registerProbeProjectionSource(t, func(_ map[string]any, _ string, ctx ReferenceContext) ([]ProjectionAnswer, error) {
		out := make([]ProjectionAnswer, len(ctx.Values))
		for i := range ctx.Values {
			out[i] = ProjectionAnswer{Kind: "listed"}
		}
		return out, nil
	})
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	require.NoError(t, loader.AddModuleFromText("acme-instance-base-conf.yang", instanceBaseProjectionModule))
	require.NoError(t, loader.AddModuleFromText(module+".yang", instanceBlockProjectionModule))
	schema, err := loader.Resolve()
	require.NoError(t, err)

	_, err = NewProjectionPlan(schema, []string{module}, []string{"network/instance/*/other"})
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal)
	require.Contains(t, refusal.Fix(), `add "`+root+`" to wants-config`)

	plan, err := NewProjectionPlan(schema, []string{module}, []string{"network/instance/*/other", root})
	require.NoError(t, err)
	require.Equal(t, []string{root}, plan.Roots())
	answer, err := plan.Project(root, map[string]any{"network": map[string]any{"instance": map[string]any{
		"red": map[string]any{"guard": map[string]any{"allow": "blue"}},
	}}})
	require.NoError(t, err)
	require.Contains(t, answer, testBlueTokenJSON)
	require.Contains(t, answer, `"value":"red"`)
}
