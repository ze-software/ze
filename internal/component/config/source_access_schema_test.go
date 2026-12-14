// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: service_blocks.go -- ServiceBlockRemoves checks startup exclusion coverage
// Related: infra/source_access_schema_test.go -- full plugin/all schema audits

package config

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	_ "github.com/ze-software/ze/internal/component/policy/yang" // Register ze-policy-conf grouping without plugin/all.
	"github.com/ze-software/ze/internal/test/yangtest"
)

func nodeDerivesFromAddressMember(typ *model.Type) bool {
	if typ == nil {
		return false
	}
	want := model.QualifiedName{Module: "ze-policy-conf", Local: "address-member"}
	for _, source := range typ.TypedefChain {
		if source.Name == want {
			return true
		}
	}
	return slices.ContainsFunc(typ.Union, nodeDerivesFromAddressMember)
}

// VALIDATES: the shared policy:source-access grouping expands into allow-from
// and deny-from leaf-lists typed as policy:address-member when used by a
// service container.
// PREVENTS: accidental edits to ze-policy-conf breaking the shared source
// access grouping contract.
func TestSourceAccessGroupingDefinesAllowAndDenyLeaves(t *testing.T) {
	probeModule := yangtest.CompilePluginModule(t, "ze-probe-source-access-grouping-conf.yang", `module ze-probe-source-access-grouping-conf {
		namespace "urn:ze:probe:source-access-grouping:conf";
		prefix probesag;
		import ze-policy-conf { prefix policy; }
		container probe-source-access {
			uses policy:source-access;
		}
	}`)
	modules := append(yang.RegisteredCompiledModules(), probeModule)
	resolved, err := yang.LinkWithBusParticipants(modules, yang.BusParticipantTargets())
	require.NoError(t, err)

	container := resolved.ModuleRoot("ze-probe-source-access-grouping-conf").DataChild("probe-source-access")
	require.True(t, container.Valid(), "probe-source-access container must resolve")

	for _, leafName := range []string{"allow-from", "deny-from"} {
		leaf := container.Node().DataChild(leafName)
		require.NotNil(t, leaf, "policy:source-access must provide %s", leafName)
		require.True(t, leaf.IsLeafList(), "%s must be a leaf-list", leafName)
		require.True(t, nodeDerivesFromAddressMember(leaf.Type), "%s must derive from policy:address-member", leafName)
	}
}

// VALIDATES: ServiceBlockRemoves covers both the access list and sibling
// listener under a service block, removes only named children under a children
// block while preserving unrelated siblings, and returns false when no block
// covers the path.
// PREVENTS: startup exclusion dropping a source access list while leaving its
// listener open, or dropping an unrelated sibling service in a shared container.
func TestServiceBlockRemovesCoversListenerAndSiblings(t *testing.T) {
	t.Cleanup(snapshotServiceBlocks())
	require.NoError(t, RegisterServiceBlock("probe/svc", "probe service"))
	require.NoError(t, RegisterServiceChildren("probe/shared", "probe shared listener", "server", "allow-from", "deny-from"))

	require.True(t, ServiceBlockRemoves("probe/svc/allow-from", "probe/svc/allow-from"))
	require.True(t, ServiceBlockRemoves("probe/svc/allow-from", "probe/svc/server"))
	require.True(t, ServiceBlockRemoves("probe/svc/deny-from", "probe/svc/server"))

	require.True(t, ServiceBlockRemoves("probe/shared/allow-from", "probe/shared/allow-from"))
	require.True(t, ServiceBlockRemoves("probe/shared/allow-from", "probe/shared/server"))
	require.True(t, ServiceBlockRemoves("probe/shared/deny-from", "probe/shared/server"))
	require.False(t, ServiceBlockRemoves("probe/shared/allow-from", "probe/shared/client"),
		"children block must leave unrelated sibling intact")

	require.False(t, ServiceBlockRemoves("probe/unregistered/allow-from", "probe/unregistered/allow-from"))
}
