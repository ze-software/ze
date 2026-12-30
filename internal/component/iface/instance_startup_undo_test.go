// Design: docs/architecture/iface/management.md -- VRF device startup found-vs-created tracking for RFC 4724 F-bit
// Related: instance_place.go -- deleteDevices, the undo that makes a VRF device again
// Related: instance_startup_state.go -- recordMadeAgain

package iface

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// Goal: a VRF device that a failed reload deleted and gave back no longer counts as
// one that outlived the restart, because the kernel dropped its routes with it.
// Method: a start finds the device of red. A reload that changes its table deletes it,
// and then fails to make the new device. The control is a reload that fails before the
// delete: the old device is still there, and so is its record. The last case fails the
// undo too, so no device is there at all.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects, the rule for F in a named
// instance (RFC 4724 Section 4.1): the VRF device was not made again.
// PREVENTS: BGP telling its neighbors that red kept forwarding, after iface undid a
// placement that had deleted the VRF device.
// Break: in instance_place.go deleteDevices, delete the call of recordMadeAgain.
func TestUndoneDeleteOfAVRFDeviceIsNoSurvivor(t *testing.T) {
	for _, tc := range []struct {
		name string
		// fails names the start of each write that fails, those of the undo included.
		fails []string
		table uint32 // of the device after the undo, 0 for no device
		state InstanceDeviceStartupState
	}{
		{"the delete fails", []string{"delete red"}, 1001, InstanceDeviceStartupFound},
		{"the new device cannot be made", []string{"create red 1051"}, 1001, InstanceDeviceStartupCreated},
		{"the old device cannot be made again either", []string{"create red"}, 0, InstanceDeviceStartupCreated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			instanceStartupDevices.reset()
			t.Cleanup(instanceStartupDevices.reset)
			k := newInstanceKernel(t, instanceLinks()...)
			k.addVRF("red", 1001, instanceAlias, LinkStateUp)
			running := instancesConfig(t, instance("red", 1001, "dum0"))
			k.place(running, nil, sdk.NewJournal())
			require.Equal(t, InstanceDeviceStartupFound, InstanceDeviceStartup("red"))

			k.fail = func(_ int, write string) bool {
				for _, start := range tc.fails {
					if strings.HasPrefix(write, start) {
						return true
					}
				}
				return false
			}
			candidate := instancesConfig(t, instance("red", 1051, "dum0"))
			_, err := placeInterfaces(candidate, running, k, sdk.NewJournal())
			require.ErrorIs(t, err, errInstanceWrite)

			assert.Equal(t, tc.table, k.tables["red"], "the table of the device after the undo")
			assert.Equal(t, tc.state, InstanceDeviceStartup("red"))
			assert.Equal(t, tc.state == InstanceDeviceStartupFound, InstanceForwardingPreserved("red"))
		})
	}
}
