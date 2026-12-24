// Design: docs/architecture/doctor-and-health-checks.md -- the probe of the BMP receiver addresses
// Related: doctor_receiver.go -- the check under test
// Related: register.go -- mustRegisterPlugin, mustRegisterDoctorCheck

package bmp

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// receiverTree builds a config with one BMP receiver server at address.
func receiverTree(t *testing.T, enabled, address string) *config.Tree {
	t.Helper()
	host, port, err := net.SplitHostPort(address)
	require.NoError(t, err)
	tree := config.NewTree()
	receiver := tree.GetOrCreateContainer("environment").GetOrCreateContainer("bmp")
	receiver.Set("enabled", enabled)
	server := config.NewTree()
	server.Set("ip", host)
	server.Set("port", port)
	receiver.AddListEntry("server", "main", server)
	return tree
}

// VALIDATES: spec-doctor-coverage-7-bgp-plugins AC-25 (local half): a receiver
// address another socket holds is a warning under
// doctor-bmp-receiver-not-listening, naming the address, the bind error and a
// running Ze as a possible holder. The daemon route and a disabled receiver
// draw nothing.
// PREVENTS: an offline `ze doctor` passing a receiver that cannot start, or
// calling a healthy router broken because its own Ze holds the port, and a
// healthy daemon reporting the port it serves itself.
func TestDoctorBMPReceiverListenProbe(t *testing.T) {
	var lc net.ListenConfig
	holder, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	address := holder.Addr().String()
	busy := receiverTree(t, "true", address)

	findings := checkBMPReceiverListen(registry.DoctorCheckContext{Tree: busy})
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBMPReceiverNotListening, findings[0].Code)
	assert.Equal(t, string(diagnostic.SeverityWarning), findings[0].Severity)
	assert.Contains(t, findings[0].Message, address)
	assert.Contains(t, findings[0].Message, "address already in use")
	assert.Contains(t, findings[0].Message, "A running Ze may hold it")
	assert.NotEmpty(t, findings[0].Fix)
	assert.NotContains(t, findings[0].Fix, "\n")

	assert.Empty(t, checkBMPReceiverListen(registry.DoctorCheckContext{Tree: busy, DaemonConfig: true}),
		"bgp-bmp-runtime answers in the daemon")
	assert.Empty(t, checkBMPReceiverListen(registry.DoctorCheckContext{Tree: receiverTree(t, "false", address)}),
		"a disabled receiver binds nothing")
	assert.Empty(t, checkBMPReceiverListen(registry.DoctorCheckContext{}))

	require.NoError(t, holder.Close())
	assert.Empty(t, checkBMPReceiverListen(registry.DoctorCheckContext{Tree: busy}),
		"a free address draws nothing")
}

// VALIDATES: AC-25 (local half): an entry that names no port is probed at the
// schema default port, where the receiver binds it.
// PREVENTS: a probe of another port, or of none, passing a receiver that
// cannot start.
func TestDoctorBMPReceiverListenProbeDefaultPort(t *testing.T) {
	endpoint, err := config.CompleteServerEndpoint(receiverListPath, "127.0.0.1", "")
	require.NoError(t, err)
	require.Equal(t, "11019", endpoint.Port, "the default ze-bmp-conf.yang states")
	address := net.JoinHostPort(endpoint.Host, endpoint.Port)

	// A failed bind means that another process holds the port, which is the
	// state this test needs.
	var lc net.ListenConfig
	if holder, err := lc.Listen(t.Context(), "tcp4", address); err == nil {
		t.Cleanup(func() { require.NoError(t, holder.Close()) })
	}

	tree := config.NewTree()
	receiver := tree.GetOrCreateContainer("environment").GetOrCreateContainer("bmp")
	receiver.Set("enabled", "true")
	server := config.NewTree()
	server.Set("ip", "127.0.0.1")
	receiver.AddListEntry("server", "main", server)

	findings := checkBMPReceiverListen(registry.DoctorCheckContext{Tree: tree})
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBMPReceiverNotListening, findings[0].Code)
	assert.Contains(t, findings[0].Message, address)
}

// VALIDATES: AC-25 (local half): the plugin registration declares the probe
// under its code, and ze show diagnostic describes the code.
// PREVENTS: a probe no `ze doctor` runs while its unit tests stay green.
func TestDoctorBMPReceiverCheckRegistered(t *testing.T) {
	registered := false
	for _, check := range registry.PluginDoctorChecks() {
		if check.Name != bmpReceiverDoctorCheck.Name {
			continue
		}
		registered = true
		assert.Equal(t, bmpPluginName, check.PluginName)
		assert.Equal(t, bmpReceiverDoctorCheck.Phase, check.Phase)
		assert.Equal(t, bmpReceiverDoctorCheck.Codes, check.Codes)
	}
	assert.True(t, registered, "register.go declares the check in the plugin registration")
	assert.NotNil(t, diagnostic.Lookup(codeDoctorBMPReceiverNotListening))
}

// VALIDATES: AC-75: a refused registration of the plugin, which declares two
// of its config checks, or of the collector check stops the program, naming
// BMP and what was refused.
// PREVENTS: a build defect that leaves the plugin or a check out while Ze runs.
func TestDoctorBMPRefusedRegistrationPanics(t *testing.T) {
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })

	reg := registry.Lookup(bmpPluginName)
	require.NotNil(t, reg, "precondition: init registered the plugin")
	err := registry.Register(*reg)
	require.Error(t, err, "precondition: a second plugin registration is refused")
	assert.PanicsWithValue(t, "BUG: bgp-bmp: registration failed: "+err.Error(),
		func() { requirePluginRegistered(registry.Register(*reg)) })

	err = diagnostic.RegisterDoctorCheck(bmpDoctorCheck)
	require.Error(t, err, "precondition: a second registration of %s is refused", bmpDoctorCheck.Name)
	assert.PanicsWithValue(t,
		"BUG: bgp-bmp: doctor check "+bmpDoctorCheck.Name+" registration failed: "+err.Error(),
		func() { mustRegisterDoctorCheck(bmpDoctorCheck) })
}
