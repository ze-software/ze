// Design: docs/architecture/plugin/rib-storage-design.md -- the receive store of a network instance that left the configuration
// Related: host.go -- dropRemovedInstances
// Related: rib_gate_instances_test.go -- newGateHost, gateCommand

package adj_rib_in

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// redBGP is the section of red's `bgp` block as the engine delivers it, and the
// empty section that announces its removal.
func redBGP(present bool) []sdk.ConfigSection {
	data := `{}`
	if present {
		data = `{"network":{"instance":{"red":{"bgp":{"router-id":"192.0.2.1"}}}}}`
	}
	return []sdk.ConfigSection{{Root: instanceRootBGP, NetworkInstance: "red", Data: data}}
}

// commitRed runs one commit of red's `bgp` block up to its final step.
func commitRed(t *testing.T, host *adjRIBHost, tx *sdk.ConfigTx[adjRIBInConfig], present bool) {
	t.Helper()
	require.NoError(t, tx.Verify(redBGP(present)))
	require.NoError(t, tx.Apply())
	require.NoError(t, host.dropRemovedInstances())
}

// newRemovalHost is a gate host whose configuration runs BGP in red.
func newRemovalHost(t *testing.T) (*adjRIBHost, *gateRecorder, *sdk.ConfigTx[adjRIBInConfig]) {
	t.Helper()
	host, told := newGateHost(t)
	tx := newAdjRIBInHostConfigTx(host, nil, &prePolicyRuntime{})
	require.NoError(t, tx.Configure(redBGP(true)))
	return host, told, tx
}

// VALIDATES: a network instance that is removed while it validates does not
// keep the validation gate enabled.
// PREVENTS: every other process asking for verdicts for ever, and refusing
// routes when nobody answers, after the last RPKI cache was removed.
// Method: the config transaction of the plugin, with a recorder in place of the
// emission of both instances.
//
// MUTATION: in dropRemovedInstances, remove delete(h.instances, inst).
func TestRemovedInstanceDoesNotKeepTheGate(t *testing.T) {
	t.Parallel()

	t.Run("remove then disable", func(t *testing.T) {
		t.Parallel()
		host, told, tx := newRemovalHost(t)
		gateCommand(t, host, "", gateEnable)
		gateCommand(t, host, "red", gateEnable)
		told.take()

		commitRed(t, host, tx, false)
		assert.Empty(t, told.take(), "the default instance still validates")
		assert.Nil(t, host.forInstanceIfExists("red"))

		gateCommand(t, host, "", gateDisable)
		assert.False(t, host.validationEnabledAnywhere())
		assert.Equal(t, []bool{false}, told.take())
	})

	t.Run("remove the last that validates", func(t *testing.T) {
		t.Parallel()
		host, told, tx := newRemovalHost(t)
		gateCommand(t, host, "red", gateEnable)
		told.take()

		commitRed(t, host, tx, false)
		assert.False(t, host.validationEnabledAnywhere())
		assert.Equal(t, []bool{false, false}, told.take(), "told in the default instance and in red")
	})
}

// VALIDATES: a network instance that is removed and added again starts with an
// empty store that does not validate, and that takes commands.
// PREVENTS: the state of the removed instance deciding routes of the new one.
//
// MUTATION: in dropRemovedInstances, remove delete(h.instances, inst).
func TestInstanceAddedAgainStartsClean(t *testing.T) {
	t.Parallel()
	host, _, tx := newRemovalHost(t)
	gateCommand(t, host, "red", gateEnable)
	before := host.forInstance("red")
	before.mu.Lock()
	before.peerUp[netip.MustParseAddr("192.0.2.2")] = true
	before.mu.Unlock()

	commitRed(t, host, tx, false)
	commitRed(t, host, tx, true)

	after := host.forInstance("red")
	require.NotSame(t, before, after)
	assert.Empty(t, after.peerUp)
	assert.False(t, host.validationEnabledAnywhere())
	gateCommand(t, host, "red", gateEnable)
	assert.True(t, host.validationEnabledAnywhere())
}

// VALIDATES: a commit that rolls back leaves the store of the instance alone.
// PREVENTS: routes of sessions that stayed up missing from the store.
//
// MUTATION: call dropRemovedInstances from the install function of
// newAdjRIBInHostConfigTx.
func TestRolledBackRemovalKeepsTheStore(t *testing.T) {
	t.Parallel()
	host, _, tx := newRemovalHost(t)
	gateCommand(t, host, "red", gateEnable)
	before := host.forInstance("red")

	require.NoError(t, tx.Verify(redBGP(false)))
	require.NoError(t, tx.Apply())
	require.Same(t, before, host.forInstance("red"), "nothing is dropped before the commit is final")
	require.NoError(t, tx.Rollback())
	require.NoError(t, host.dropRemovedInstances())
	assert.Same(t, before, host.forInstance("red"))
	assert.True(t, host.validationEnabledAnywhere())
}

// VALIDATES: the plugin is told when the `bgp` block of an instance changes.
// PREVENTS: a removal that never reaches dropRemovedInstances.
//
// MUTATION: remove instanceRootBGP from the ConfigReads in register.go.
func TestReadsTheBGPBlockOfEachInstance(t *testing.T) {
	t.Parallel()
	reg := registry.Lookup(adjRIBInPluginName)
	require.NotNil(t, reg)
	assert.Contains(t, reg.ConfigReads, instanceRootBGP)
	assert.NotContains(t, reg.ConfigRoots, instanceRootBGP, "bgp owns the block")
}
