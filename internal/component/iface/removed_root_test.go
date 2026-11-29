package iface

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestRemovedRootWithdrawsWhatTheOwnerProgrammed delivers the interface
// section the way a reload delivers a removed root to an owner that keeps
// running because another running plugin requires it (connected pulls the
// interface component on Linux): the root arrives as "{}"
// (reloadConfigSections, internal/component/plugin/server).
//
// VALIDATES: the emptied root parses to a config with nothing in it, verify
// accepts it where the build has an interface backend, and the apply deletes
// the dummy the previous config created while the physical interface stays.
// PREVENTS: a kept owner that reads its removed section as "nothing changed"
// and leaves the interfaces it created in the kernel after the operator
// removed the block.
func TestRemovedRootWithdrawsWhatTheOwnerProgrammed(t *testing.T) {
	resetAddressOwners(t)
	b := &fakeBackend{ifaces: map[string]fakeIface{
		"eth0":    {name: "eth0", linkType: zeTypeEthernet, mac: "02:00:00:00:00:01", state: "up"},
		"dum-old": {name: "dum-old", linkType: TypeDummy},
	}}
	previous := mustParseIfaceJSON(t, `{"interface": {"ethernet": {"eth0": {}}, "dummy": {"dum-old": {}}}}`)

	removed := []sdk.ConfigSection{{Root: configRootInterface, Data: "{}"}}
	cfg, err := parseResolvedIfaceSections(removed)
	require.NoError(t, err)
	require.Empty(t, cfg.Ethernet, "an emptied root configures no ethernet")
	require.Empty(t, cfg.Dummy, "an emptied root configures no dummy")
	if DefaultBackendName() != "" {
		_, err := parseAndVerifyIfaceSections(removed)
		require.NoError(t, err, "verify must accept the removal of the interface block")
	}

	errs := applyConfig(cfg, previous, b)
	require.Empty(t, errs, "the removal must apply cleanly")
	require.True(t, b.deleted["dum-old"], "the dummy the removed block created must be deleted")
	require.False(t, b.deleted["eth0"], "a physical interface is never deleted")
}
