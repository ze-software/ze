// Design: docs/architecture/doctor-and-health-checks.md -- "Discovery beats enumeration", the image server's endpoints

package doctor

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// useImageDevices stands in a host that holds only these kernel devices, each
// with the IPv4 address given.
func useImageDevices(t *testing.T, devices map[string]string) {
	t.Helper()
	old := imageDeviceIPv4
	imageDeviceIPv4 = func(device string) (netip.Addr, error) {
		address, held := devices[device]
		if !held {
			return netip.Addr{}, errors.New("no such device")
		}
		return netip.ParseAddr(address)
	}
	t.Cleanup(func() { imageDeviceIPv4 = old })
}

// imageServerTree enables the image server on port 8080 and these interfaces.
func imageServerTree(names ...string) *config.Tree {
	tree := config.NewTree()
	image := tree.GetOrCreateContainer("service").GetOrCreateContainer("image-server")
	image.Set("enabled", "true")
	image.Set("listen-port", "8080")
	if len(names) > 0 {
		image.SetSlice("listen-interface", names)
	}
	return tree
}

// checkImageServer runs checkListeners with a bind probe that binds nothing.
// It answers the image server addresses the probe was asked for, and the
// findings under the image server's code.
func checkImageServer(t *testing.T, tree *config.Tree) (probed []string, findings []diagnostic.Diagnostic) {
	t.Helper()
	old := listenerProbe
	listenerProbe = func(l serviceListener) error {
		if l.code == codeDoctorImageListen {
			probed = append(probed, listenerAddress(l))
		}
		return nil
	}
	t.Cleanup(func() { listenerProbe = old })

	diags := checkListeners(tree, false)
	for i := range diags {
		if diags[i].Code == codeDoctorImageListen {
			findings = append(findings, diags[i])
		}
	}
	return probed, findings
}

// TestImageServerProbesEachNamedInterface names two interfaces, one of them
// bound to another kernel device by os-name.
//
// VALIDATES: doctor probes the configured port on the address of each named
// interface, and reads the device through the os-name selector.
// PREVENTS: a probe of 0.0.0.0, which reports a port another program holds on
// an address the image server never binds, and a check of the first name only.
func TestImageServerProbesEachNamedInterface(t *testing.T) {
	useImageDevices(t, map[string]string{"eth0": "192.0.2.1", "enp7s0": "198.51.100.1"})
	tree := imageServerTree("eth0", "install")
	entry := config.NewTree()
	entry.Set("os-name", "enp7s0")
	tree.GetOrCreateContainer("interface").AddListEntry("ethernet", "install", entry)

	probed, findings := checkImageServer(t, tree)
	assert.Equal(t, []string{"192.0.2.1:8080", "198.51.100.1:8080"}, probed)
	assert.Empty(t, findings)
}

// TestImageServerReportsUnresolvedInterface names one interface the host has
// and one it does not.
//
// VALIDATES: doctor reports the absent interface by name, with the commands
// that replace it, and still probes the other one.
// PREVENTS: an interface the server skips at start going unreported.
func TestImageServerReportsUnresolvedInterface(t *testing.T) {
	useImageDevices(t, map[string]string{"eth0": "192.0.2.1"})

	probed, findings := checkImageServer(t, imageServerTree("eth9", "eth0"))
	assert.Equal(t, []string{"192.0.2.1:8080"}, probed)
	require.Len(t, findings, 1)
	assert.Equal(t, diagnostic.SeverityWarning, findings[0].Severity)
	assert.Contains(t, findings[0].Message, "the image server cannot listen on interface eth9: no such device")
	assert.Equal(t, "service/image-server/listen-interface", findings[0].Path)
	assert.Equal(t, "set service image-server listen-interface <interface>\n"+
		"delete service image-server listen-interface eth9", findings[0].Fix)
}

// TestImageServerWithNoInterfaceIsLeftToTheValidator enables the server and
// names no interface.
//
// VALIDATES: doctor probes nothing and reports nothing of its own, because the
// config validator refuses that block.
// PREVENTS: the return of the probe on every address, or one mistake reported
// twice.
func TestImageServerWithNoInterfaceIsLeftToTheValidator(t *testing.T) {
	useImageDevices(t, map[string]string{"eth0": "192.0.2.1"})

	probed, findings := checkImageServer(t, imageServerTree())
	assert.Empty(t, probed)
	assert.Empty(t, findings)
}

// TestDeviceIPv4RefusesAnAbsentDevice reads a device name no host holds.
//
// VALIDATES: the real lookup answers an error that says the device was not
// found, never a zero address.
// PREVENTS: a probe of an invalid address in place of a finding.
func TestDeviceIPv4RefusesAnAbsentDevice(t *testing.T) {
	address, err := deviceIPv4("ze-no-such-dev")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "the device was not found on this host")
	assert.False(t, address.IsValid())
}
