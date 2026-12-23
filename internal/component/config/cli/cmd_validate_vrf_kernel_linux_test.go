//go:build linux

// Design: docs/architecture/cli/command-namespacing.md -- a named network instance on a kernel without VRF
// Related: cmd_validate_network_instance_test.go -- the same config where the kernel is not the subject

package cli

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/kernelrelease"
)

// vrfKernelCapability is the subsystem that the kernel interface backend enrolls
// for the VRF devices (internal/plugins/iface/netlink).
const vrfKernelCapability = "iface-vrf"

// enrolVRFKernel leaves the shipped VRF requirement as the only one enrolled, with
// a kernel that answers state. The rule that says when it is needed stays the shipped one.
func enrolVRFKernel(t *testing.T, state kernelcap.State) {
	t.Helper()
	enrolled := kernelcap.Capabilities()
	at := slices.IndexFunc(enrolled, func(c kernelcap.Capability) bool { return c.Subsystem == vrfKernelCapability })
	require.GreaterOrEqual(t, at, 0, "the kernel interface backend enrolls %s", vrfKernelCapability)
	vrf := enrolled[at]
	vrf.Probe = func() kernelcap.Result { return kernelcap.Result{State: state} }

	t.Cleanup(kernelcap.SnapshotForTest())
	kernelcap.ResetForTest()
	kernelcap.EnrolForTest(vrf)
}

// readInstanceTree answers the tree that the start and the reload judge.
func readInstanceTree(t *testing.T, content string) *config.Tree {
	t.Helper()
	loaded, err := config.ReadConfig(content, "test.conf", nil)
	require.NoError(t, err)
	return loaded.Tree
}

// TestInstanceNeedsVRFKernel asks the four doors of a config about a network
// instance: `ze config validate`, the check of a commit, a start and a reload.
//
// VALIDATES: spec-vrf-3-linux-instances AC-9: without VRF in the kernel each door
// refuses a config with an instance, and names the kernel option and, on a
// distribution kernel, the module. A config with no instance passes each door,
// and so does one with an instance when the kernel has VRF.
// PREVENTS: a config that validates and then stops the router at its next start,
// and a router with no instance that a kernel without VRF stops.
// MUTATION: delete the iface-vrf entry in register_link_requirements_linux.go, and
// enrolVRFKernel fails. Make its InUse answer false, and the absent case is accepted.
// Make it answer true, and the case with no instance is refused. Delete the
// kernelcap.Refuse call in cmd_validate.go, and the first two doors accept.
//
// Method: the shipped requirement, with the answer of the kernel replaced. What a
// refused reload leaves running is TestReloadRefusalKeepsRunningConfig (cmd/ze/hub).
func TestInstanceNeedsVRFKernel(t *testing.T) {
	const noInstance = `interface { backend kernel; dummy d0 { } } network { }`
	const loadFailed = "module vrf on 6.12.48+deb13-amd64 failed to load"
	record := &kernelcap.LoadRecord{
		KernelRelease:  "6.12.48+deb13-amd64",
		KernelIdentity: kernelrelease.IdentityVendor,
		VendorFamily:   string(kernelcap.FamilyDebian),
		Precondition:   kernelcap.PreconditionOK,
		Outcomes:       []kernelcap.ModuleOutcome{{Module: "vrf", Status: kernelcap.ModuleStatusFailed}},
	}
	kernelcap.SetStartLoadRecord(record)
	t.Cleanup(kernelcap.ResetStartLoadRecordForTest)

	for _, tc := range []struct {
		name, content string
		state         kernelcap.State
		refused       bool
	}{
		{"instance and no VRF", correctInstanceConfig, kernelcap.StateAbsent, true},
		{"instance and VRF", correctInstanceConfig, kernelcap.StatePresent, false},
		{"no instance and no VRF", noInstance, kernelcap.StateAbsent, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			enrolVRFKernel(t, tc.state)
			tree := readInstanceTree(t, tc.content)

			findings := diagsBySeverity(runValidation(tc.content, "test.conf").Diagnostics, diagnostic.SeverityError)
			doors := []struct {
				name string
				err  error
				// module is how this door names the module to load.
				module string
			}{
				{"commit", ValidateContentWithContext(tc.content, "test.conf", config.DaemonValidationContext(true)), loadFailed},
				{"start", kernelcap.RefuseForStart(tree, record), loadFailed},
				{"reload", kernelcap.RefuseForReload(tree), "sudo modprobe -- vrf"},
			}

			if !tc.refused {
				assert.Empty(t, findings, "ze config validate")
				for _, door := range doors {
					assert.NoError(t, door.err, door.name)
				}
				return
			}
			require.Len(t, findings, 1)
			assert.Equal(t, "config-kernel-capability", findings[0].Code)
			assert.Contains(t, findings[0].Message, "the kernel holds no CONFIG_NET_VRF, which network instance requires")
			assert.Contains(t, findings[0].Message, loadFailed)
			for _, door := range doors {
				assert.ErrorContains(t, door.err, "CONFIG_NET_VRF", door.name)
				assert.ErrorContains(t, door.err, door.module, door.name)
			}
		})
	}
}
