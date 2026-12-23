// Design: docs/architecture/doctor-and-health-checks.md -- "Discovery beats enumeration", the TFTP server's endpoints

package doctor

import (
	"errors"
	"net/netip"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// tftpServerTree enables the TFTP server on these interfaces.
func tftpServerTree(names ...string) *config.Tree {
	tree := config.NewTree()
	tftp := tree.GetOrCreateContainer("service").GetOrCreateContainer("tftp-server")
	tftp.Set("enabled", "true")
	if len(names) > 0 {
		tftp.SetSlice("listen-interface", names)
	}
	return tree
}

// checkTFTPServer runs checkListeners with a bind probe that answers refusal
// and binds nothing. It answers the devices and addresses the probe was asked
// for, and the findings under the TFTP server's code.
func checkTFTPServer(t *testing.T, tree *config.Tree, refusal error) (probed []string, findings []diagnostic.Diagnostic) {
	t.Helper()
	old := listenerProbe
	listenerProbe = func(l serviceListener) error {
		if l.code != codeDoctorTFTPListen {
			return nil
		}
		probed = append(probed, l.device+" "+listenerAddress(l))
		return refusal
	}
	t.Cleanup(func() { listenerProbe = old })

	diags := checkListeners(tree, false)
	for i := range diags {
		if diags[i].Code == codeDoctorTFTPListen {
			findings = append(findings, diags[i])
		}
	}
	return probed, findings
}

// TestTFTPServerProbesEachNamedInterface names two interfaces, one of them
// bound to another kernel device by os-name.
//
// VALIDATES: doctor probes port 69 on the kernel device of each named
// interface, and reads the device through the os-name selector.
// PREVENTS: one probe of 0.0.0.0:69 with no device, which reports a port
// another program holds on a device the TFTP server never binds.
// MUTATION: leave l.device empty in tftpListeners, and the devices are gone.
func TestTFTPServerProbesEachNamedInterface(t *testing.T) {
	useImageDevices(t, map[string]string{"eth0": "192.0.2.1", "enp7s0": "198.51.100.1"})
	tree := tftpServerTree("eth0", "install")
	entry := config.NewTree()
	entry.Set("os-name", "enp7s0")
	tree.GetOrCreateContainer("interface").AddListEntry("ethernet", "install", entry)

	probed, findings := checkTFTPServer(t, tree, nil)
	assert.Equal(t, []string{"eth0 0.0.0.0:69", "enp7s0 0.0.0.0:69"}, probed)
	assert.Empty(t, findings)
}

// TestTFTPServerProbesAnInterfaceWithOnlyIPv6 names a device that is present
// and holds no IPv4 address.
//
// VALIDATES: doctor probes it and reports nothing, because the TFTP server
// binds the device and not an address of it.
// PREVENTS: the image server's rule, which needs an IPv4 address, reporting a
// TFTP listener that serves.
// MUTATION: drop the errNoIPv4Address test in tftpListeners, and it is a
// finding.
func TestTFTPServerProbesAnInterfaceWithOnlyIPv6(t *testing.T) {
	old := imageDeviceIPv4
	imageDeviceIPv4 = func(string) (netip.Addr, error) { return netip.Addr{}, errNoIPv4Address }
	t.Cleanup(func() { imageDeviceIPv4 = old })

	probed, findings := checkTFTPServer(t, tftpServerTree("eth0"), nil)
	assert.Equal(t, []string{"eth0 0.0.0.0:69"}, probed)
	assert.Empty(t, findings)
}

// TestTFTPServerReportsAnAbsentInterface names one interface the host has and
// one it does not.
//
// VALIDATES: doctor reports the absent interface by name, with the commands
// that replace it, and still probes the other one.
// PREVENTS: an interface the server skips at start going unreported.
func TestTFTPServerReportsAnAbsentInterface(t *testing.T) {
	useImageDevices(t, map[string]string{"eth0": "192.0.2.1"})

	probed, findings := checkTFTPServer(t, tftpServerTree("eth9", "eth0"), nil)
	assert.Equal(t, []string{"eth0 0.0.0.0:69"}, probed)
	require.Len(t, findings, 1)
	assert.Equal(t, diagnostic.SeverityWarning, findings[0].Severity)
	assert.Contains(t, findings[0].Message, "the TFTP server cannot listen on interface eth9: no such device")
	assert.Equal(t, "service/tftp-server/listen-interface", findings[0].Path)
	assert.Equal(t, "set service tftp-server listen-interface <interface>\n"+
		"delete service tftp-server listen-interface eth9", findings[0].Fix)
}

// TestTFTPServerNamesTheDeviceOfARefusedProbe holds port 69 on one device.
//
// VALIDATES: the finding for a port in use names the device, which the address
// 0.0.0.0 does not.
// PREVENTS: a report that sends the operator to every interface of the host.
func TestTFTPServerNamesTheDeviceOfARefusedProbe(t *testing.T) {
	useImageDevices(t, map[string]string{"eth0": "192.0.2.1"})

	_, findings := checkTFTPServer(t, tftpServerTree("eth0"), errors.Join(syscall.EADDRINUSE))
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, "cannot listen on 0.0.0.0:69 for tftp on device eth0")
	assert.Equal(t, "sudo ss -lunp 'sport = :69'", findings[0].Fix)
}

// TestTFTPServerWithNoInterfaceIsLeftToTheValidator enables the server and
// names no interface.
//
// VALIDATES: doctor probes nothing and reports nothing of its own, because the
// config validator refuses that block.
// PREVENTS: the return of the probe on every address, or one mistake reported
// twice.
func TestTFTPServerWithNoInterfaceIsLeftToTheValidator(t *testing.T) {
	useImageDevices(t, map[string]string{"eth0": "192.0.2.1"})

	probed, findings := checkTFTPServer(t, tftpServerTree(), nil)
	assert.Empty(t, probed)
	assert.Empty(t, findings)
}
