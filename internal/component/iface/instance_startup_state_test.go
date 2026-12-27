// Design: docs/architecture/iface/management.md -- VRF device startup found-vs-created tracking for RFC 4724 F-bit
// Related: instance_startup_state.go -- InstanceDeviceStartup, InstanceForwardingPreserved
// Related: instance_place.go -- placeInterfaces

package iface

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestForwardingStatePerInstance verifies that iface tracks per-VRF whether a
// named network instance's VRF device already existed with its configured
// routing table at startup (InstanceDeviceStartupFound) versus being created
// or recreated for a table mismatch (InstanceDeviceStartupCreated), and fails
// closed (InstanceDeviceStartupUnknown / false) for unrecorded or default
// instances.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-27 -- RFC 4724 Forwarding State
// (F-bit) signal per instance: persisted VRF device+table answers Found/true;
// newly created or table-changed VRF device answers Created/false; a second
// startup placeInterfaces pass (placeMembers) never flips Created to Found.
// PREVENTS: setting the RFC 4724 F-bit on a VRF whose kernel table was freshly
// created or recreated, or clearing it for a VRF whose device survived restart.
func TestForwardingStatePerInstance(t *testing.T) {
	instanceStartupDevices.reset()
	t.Cleanup(instanceStartupDevices.reset)

	assert.Equal(t, InstanceDeviceStartupUnknown, InstanceDeviceStartup(""))
	assert.Equal(t, InstanceDeviceStartupUnknown, InstanceDeviceStartup("default"))
	assert.Equal(t, InstanceDeviceStartupUnknown, InstanceDeviceStartup("red"))
	assert.False(t, InstanceForwardingPreserved(""))
	assert.False(t, InstanceForwardingPreserved("default"))
	assert.False(t, InstanceForwardingPreserved("red"))

	k := newInstanceKernel(t,
		fakeIface{name: "dum0", linkType: TypeDummy, index: 2, state: LinkStateUp},
		fakeIface{name: "dum1", linkType: TypeDummy, index: 3, state: LinkStateUp},
		fakeIface{name: "dum2", linkType: TypeDummy, index: 4, state: LinkStateUp},
		fakeIface{name: "dum3", linkType: TypeDummy, index: 5, state: LinkStateUp},
	)
	// red already exists with Ze's mark and the right table (persisted across restart).
	k.addVRF("red", 1001, instanceAlias, LinkStateUp)
	// gold already exists with no alias and the right table (adopted without recreation).
	k.addVRF("gold", 1004, "", LinkStateUp)
	// green already exists with Ze's mark but a DIFFERENT table (must be deleted and recreated).
	k.addVRF("green", 1099, instanceAlias, LinkStateUp)
	// blue does not exist yet (must be created fresh).

	cfg := instancesConfig(t,
		instance("red", 1001, "dum0"),
		instance("blue", 1002, "dum1"),
		instance("green", 1003, "dum2"),
		instance("gold", 1004, "dum3"),
	)

	// First startup placement pass (before device creation).
	_, err := placeInterfaces(cfg, nil, k, sdk.NewJournal())
	require.NoError(t, err)

	assert.Equal(t, InstanceDeviceStartupFound, InstanceDeviceStartup("red"))
	assert.True(t, InstanceForwardingPreserved("red"))
	assert.Equal(t, InstanceDeviceStartupFound, InstanceDeviceStartup("gold"))
	assert.True(t, InstanceForwardingPreserved("gold"))
	assert.Equal(t, InstanceDeviceStartupCreated, InstanceDeviceStartup("blue"))
	assert.False(t, InstanceForwardingPreserved("blue"))
	assert.Equal(t, InstanceDeviceStartupCreated, InstanceDeviceStartup("green"))
	assert.False(t, InstanceForwardingPreserved("green"))
	assert.Equal(t, InstanceDeviceStartupUnknown, InstanceDeviceStartup("missing"))
	assert.False(t, InstanceForwardingPreserved("missing"))

	// Second startup placement pass (mirrors placeMembers after devices exist):
	// blue and green now exist in the kernel, but MUST stay Created!
	_, err = placeInterfaces(cfg, nil, k, sdk.NewJournal())
	require.NoError(t, err)
	assert.Equal(t, InstanceDeviceStartupFound, InstanceDeviceStartup("red"))
	assert.Equal(t, InstanceDeviceStartupFound, InstanceDeviceStartup("gold"))
	assert.Equal(t, InstanceDeviceStartupCreated, InstanceDeviceStartup("blue"))
	assert.Equal(t, InstanceDeviceStartupCreated, InstanceDeviceStartup("green"))

	// A subsequent live reload that changes red's table recreates red's VRF device,
	// so red is no longer marked Found.
	cfgReload := instancesConfig(t,
		instance("red", 1051, "dum0"),
		instance("blue", 1002, "dum1"),
		instance("green", 1003, "dum2"),
	)
	_, err = placeInterfaces(cfgReload, cfg, k, sdk.NewJournal())
	require.NoError(t, err)
	assert.Equal(t, InstanceDeviceStartupCreated, InstanceDeviceStartup("red"))
	assert.False(t, InstanceForwardingPreserved("red"))
	assert.Equal(t, InstanceDeviceStartupUnknown, InstanceDeviceStartup("gold"))
	assert.False(t, InstanceForwardingPreserved("gold"))
}
