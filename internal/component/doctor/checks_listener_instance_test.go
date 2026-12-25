// Design: docs/architecture/doctor-and-health-checks.md -- "Discovery beats enumeration", a listener in a network instance
// Related: checks_listener.go -- collectSchemaListeners, probeListener, listenerProbeFinding

package doctor

import (
	"errors"
	"net"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// instanceSSHTree enables SSH with two entries on 0.0.0.0 port 2222, one in the
// default network instance and one in mgmt.
func instanceSSHTree() *config.Tree {
	tree := config.NewTree()
	ssh := tree.GetOrCreateContainer("environment").GetOrCreateContainer("ssh")
	ssh.Set("enabled", "true")
	for name, instance := range map[string]string{"main": "", "oob": "mgmt"} {
		entry := config.NewTree()
		entry.Set("ip", "0.0.0.0")
		entry.Set("port", "2222")
		if instance != "" {
			entry.Set("network-instance", instance)
		}
		ssh.AddListEntry("server", name, entry)
	}
	return tree
}

// TestListenerProbedInItsInstance reads the endpoints doctor probes for two SSH
// entries with the same address and port.
//
// VALIDATES: spec-vrf-management-listeners, the doctor probe of a listener: the
// entry in mgmt is probed on the VRF device mgmt, and the one in the default
// instance on no device.
// PREVENTS: a probe in the default instance alone, which reports the address of
// a named instance as absent, or its port as taken by another instance.
// MUTATION: delete the line `device: ep.Device(),` in collectSchemaListeners.
func TestListenerProbedInItsInstance(t *testing.T) {
	listeners, err := collectSchemaListeners(instanceSSHTree())
	require.NoError(t, err)

	var devices []string
	for i := range listeners {
		if listeners[i].port == "2222" {
			assert.Equal(t, "0.0.0.0", listeners[i].host)
			devices = append(devices, listeners[i].device)
		}
	}
	assert.ElementsMatch(t, []string{"", "mgmt"}, devices)
}

// TestInstanceProbeOpensATCPSocket probes a TCP listener on a device this host
// does not have.
//
// VALIDATES: the probe of a TCP listener with a device opens a TCP socket on
// that device, and an absent device fails it.
// PREVENTS: a UDP probe, which finds a TCP port free that another program holds,
// and a probe with no device, which opens in the default instance.
// MUTATION: call bindDeviceProbe in place of bindInstanceProbe in probeListener
// (the network is udp4, or the probe binds), or call bindProbe there (it binds).
func TestInstanceProbeOpensATCPSocket(t *testing.T) {
	listener := tcpListener("ssh", "0.0.0.0", "0", codeDoctorListenUnavailable)
	require.NoError(t, probeListener(listener), "a probe with no device")

	listener.device = "ze-absent0"
	err := probeListener(listener)
	require.Error(t, err, "a probe on an absent device")
	var refused *net.OpError
	require.True(t, errors.As(err, &refused), "the refusal is of a socket: %v", err)
	assert.Equal(t, "tcp", refused.Net)
}

// TestInstanceProbeFindingNamesTheInstance judges a refused probe of a listener
// in mgmt, and of one in the default instance.
//
// VALIDATES: the finding names the network instance after the service, and the
// text for the default instance stays as it was.
// PREVENTS: a finding for 0.0.0.0:22 that does not say which of two listeners it
// is about.
// MUTATION: use " on device " for each network in listenerProbeFinding.
func TestInstanceProbeFindingNamesTheInstance(t *testing.T) {
	listener := tcpListener("ssh", "0.0.0.0", "22", codeDoctorListenUnavailable)
	plain := listenerProbeFinding(&textbuf.Buffer{}, listener, bgpProbeRefusal(syscall.EADDRINUSE))
	assert.Contains(t, plain.Message, "cannot listen on 0.0.0.0:22 for ssh: ")

	listener.device = "mgmt"
	finding := listenerProbeFinding(&textbuf.Buffer{}, listener, bgpProbeRefusal(syscall.EADDRINUSE))
	assert.Equal(t, codeDoctorListenUnavailable, finding.Code)
	assert.Equal(t, diagnostic.SeverityWarning, finding.Severity)
	assert.Contains(t, finding.Message, "cannot listen on 0.0.0.0:22 for ssh in network instance mgmt: ")
	assert.Equal(t, "sudo ss -ltnp 'sport = :22'", finding.Fix)
}
