// Design: docs/architecture/config/yang-config-design.md -- external reference projections.
// Related: startup.go -- engineStartupSink.onRegistration and doctor root claims.

package server

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	_ "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/test/externalyang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: the imported type alone supplies completion, validation and normalization.
// PREVENTS: reporting the projection's read of policy as a request or an ownership claim.
func TestExternalModuleLeafNeedsNoRegistration(t *testing.T) {
	t.Cleanup(config.ResetDeclaredSchemasForTest())
	t.Cleanup(stage1.SetExternalConfigRootsForTest(nil))
	owner := externalyang.AddressConfig()
	input := &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		WantsConfig:     owner.WantsConfig,
	}
	for _, declaration := range []externalyang.ConfigDeclaration{owner, externalyang.AddressRules()} {
		module := declaration.Module
		input.Schemas = append(input.Schemas, rpc.SchemaDecl{
			Module: module.Name, Namespace: module.Namespace, YANGText: module.Text,
		})
	}
	modules := stage1.DeclaredModules(owner.Plugin, input.Schemas)
	wants := map[string][]string{owner.Plugin: input.WantsConfig}
	require.NoError(t, config.PublishExternalDeclarations(modules, wants))
	joined, err := yang.DefaultLoader()
	require.NoError(t, err)
	plan := joined.Projection(owner.Plugin)
	require.NotNil(t, plan)
	require.Equal(t, []string{"policy"}, plan.Reads("acme-access"))

	s, _ := newLifecycleStartupServer(t)
	proc := process.NewProcess(externalBlock(owner.Plugin))
	sink := &engineStartupSink{s: s, proc: proc}
	require.NoError(t, sink.onRegistration(input))
	require.Equal(t, []string{"acme-access"}, input.WantsConfig)
	require.Equal(t, []string{"acme-access"}, proc.Registration().WantsConfigRoots)
	require.Empty(t, proc.Registration().ConfigReads)
	require.Empty(t, registryConfigRoots(proc.Config()))
	require.Equal(t, map[string][]string{owner.Plugin: {"acme-access"}}, stage1.ExternalConfigRoots())

	schema, err := config.SchemaOf(joined)
	require.NoError(t, err)
	validator := yang.NewValidator(joined)
	parse := func(value string) map[string]any {
		t.Helper()
		tree, err := config.NewParser(schema).Parse(
			"policy { address-group noc { cidr [ 192.0.2.1 ]; } }\nacme-access { from " + value + "; }")
		require.NoError(t, err)
		return tree.ToPluginMap()
	}
	root := parse("@noc")
	require.Empty(t, validator.ValidateReferences(root))
	choices := validator.ReferenceInstances(root, []string{"acme-access", "from"})
	require.Contains(t, choices, "@noc")
	require.NotContains(t, choices, "@nco")
	failures := validator.ValidateReferences(parse("@nco"))
	require.Len(t, failures, 1)
	require.Equal(t, owner.Plugin, failures[0].ExternalEndpoint)
	require.Contains(t, failures[0].Message, "set policy address-group nco cidr <prefix>, or delete acme-access from @nco")
	host := parse("192.0.2.7")
	require.Empty(t, validator.ValidateReferences(host))
	require.Equal(t, map[string]any{"from": "192.0.2.7/32"}, host["acme-access"])
}
