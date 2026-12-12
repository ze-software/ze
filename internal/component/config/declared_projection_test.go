// Design: docs/architecture/config/yang-config-design.md -- offline declarations.
// Related: declared_schemas_test.go -- declaration-only external fixture.

package config

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func init() {
	yang.RegisterContextReferenceSource("fixture-projected", func(_ map[string]any, _ []string, _ yang.ReferenceContext) yang.ReferenceAnswer {
		return yang.ReferenceAnswer{Check: func(value string) error {
			if value == "missing" {
				return opererr.New("Missing value", "The name is unknown", "set acme-data name missing")
			}
			return nil
		}}
	})
	yang.RegisterProjectionSource("fixture-projected", "acme-data", func(section map[string]any, path string, ctx yang.ReferenceContext) ([]yang.ProjectionAnswer, error) {
		if len(ctx.Values) == 0 {
			return nil, nil
		}
		if section["name"] != ctx.Values[0] {
			return nil, opererr.New(path+" cannot be projected", "the names differ", "set acme-data name "+ctx.Values[0])
		}
		return []yang.ProjectionAnswer{{Kind: "literal"}}, nil
	})
}

func projectionDeclaration(t *testing.T, roots []string) (string, string) {
	t.Helper()
	offlineProcess(t)
	run, _, runs := declaringPlugin(t, &rpc.DeclareRegistrationInput{
		WantsConfig: roots,
		Schemas: []rpc.SchemaDecl{{
			Module: "acme-projected-conf", Namespace: "urn:acme:projected",
			YANGText: `module acme-projected-conf {
				namespace "urn:acme:projected";
				prefix acme;
				import ze-extensions { prefix ze; }
				typedef member { type string; ze:reference "fixture-projected"; }
				container acme-projected { leaf from { type member; } }
				container acme-data { leaf name { type string; } }
			}`,
		}},
	})
	return configDeclaring("acme", run, "acme-projected { from west; }"), runs
}

// VALIDATES: a read dependency alone cannot satisfy the explicit root request.
// PREVENTS: publishing a module whose projected values cannot reach the endpoint.
func TestDeclaredProjectionRequiresRoot(t *testing.T) {
	text, runs := projectionDeclaration(t, []string{"acme-data"})
	_, err := PublishDeclaredSchemas(ConfigSource{Text: text})
	require.ErrorContains(t, err, "acme-projected-conf:from")
	require.ErrorContains(t, err, "wants-config")
	require.ErrorContains(t, err, "acme-projected")
	require.False(t, yang.ModuleSetFixed())
	require.Zero(t, runCount(t, runs))
}

// VALIDATES: query mode resolves each candidate against its own dependency.
// PREVENTS: accepting a section whose reference check passes but projection fails.
func TestDeclaredProjectionOffline(t *testing.T) {
	text, runs := projectionDeclaration(t, []string{"acme-projected"})
	schema, _, err := SchemaWithDeclaredPlugins(ConfigSource{Text: text})
	require.NoError(t, err)
	for _, name := range []string{"west", "east"} {
		tree, parseErr := NewParser(schema).Parse(text + "\nacme-data { name " + name + "; }")
		require.NoError(t, parseErr)
		err = refuseInvalidCustomSections(tree)
		if name == "west" {
			require.NoError(t, err)
		} else {
			require.ErrorContains(t, err, "acme-projected from cannot be projected")
		}
	}
	require.Zero(t, runCount(t, runs))
}

// VALIDATES: a grouping used by an augment belongs to the declaring endpoint.
// PREVENTS: blaming the shared parent or reusing an old plan after removal.
func TestDeclaredProjectionSharedOwner(t *testing.T) {
	offlineProcess(t)
	modules := []yang.ExternalModule{
		{
			Plugin: "base", Module: "acme-base-conf", Namespace: "urn:acme:base",
			Text: `module acme-base-conf {
				namespace "urn:acme:base";
				prefix base;
				import ze-extensions { prefix ze; }
				typedef member { type string; ze:reference "fixture-projected"; }
				container shared { leaf main { type member; } }
			}`,
		},
		{
			Plugin: "guard", Module: "acme-guard-conf", Namespace: "urn:acme:guard",
			Text: `module acme-guard-conf {
				namespace "urn:acme:guard";
				prefix guard;
				import acme-base-conf { prefix base; }
				grouping rules { list source { key "name"; leaf name { type base:member; } } }
				augment "/base:shared" { uses rules; }
			}`,
		},
	}
	wants := map[string][]string{"base": {"shared"}}
	err := PublishExternalDeclarations(modules, wants)
	require.ErrorContains(t, err, "guard")
	require.ErrorContains(t, err, "acme-guard-conf:name")
	require.ErrorContains(t, err, "shared")
	wants["guard"] = []string{"shared"}
	require.NoError(t, PublishExternalDeclarations(modules, wants))
	active, err := yang.DefaultLoader()
	require.NoError(t, err)
	require.Equal(t, []string{"base", "guard"}, active.ProjectionEndpoints())
	plan := active.Projection("guard")
	require.NotNil(t, plan)
	require.Equal(t, []string{"shared"}, plan.Roots())
	require.Equal(t, []string{"acme-data"}, plan.Reads("shared"))
	require.ErrorContains(t, plan.CheckRoots(nil), "wants-config")
	data := map[string]any{"shared": map[string]any{
		"main":   "missing",
		"source": map[string]any{"missing": map[string]any{}},
	}}
	failures := yang.NewValidator(active).ValidateReferences(data)
	require.Len(t, failures, 2)
	require.Equal(t, "base", failures[0].ExternalEndpoint)
	require.Equal(t, "guard", failures[1].ExternalEndpoint)
	require.ErrorContains(t, failures[1].Unwrap(), "Missing value")

	offlineProcess(t)
	require.NoError(t, PublishExternalDeclarations(modules[:1], wants))
	replacement, err := yang.DefaultLoader()
	require.NoError(t, err)
	require.Nil(t, replacement.Projection("guard"))
	require.Same(t, plan, active.Projection("guard"))
}
