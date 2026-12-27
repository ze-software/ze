// Design: docs/architecture/doctor-and-health-checks.md -- doctor listener check uses shared management listener resolver
// Design: docs/architecture/config/environment.md -- AC-17, AC-18, AC-19 listen-variable and list-entry override rules
// Related: checks_listener.go -- collectSchemaListenersWithFindings, checkListeners

package doctor

import (
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
)

func clearDoctorListenEnv(t *testing.T) {
	t.Helper()
	t.Cleanup(env.ClearCLI)
	t.Cleanup(env.ResetCache)
	t.Cleanup(config.ResetDaemonManagementResolveInputs)
	env.ClearCLI()
	config.ResetDaemonManagementResolveInputs()
	for _, key := range []string{
		"ze.web.listen",
		"ze.web.enabled",
		"ze.mcp.listen",
		"ze.mcp.enabled",
		"ze.looking-glass.listen",
		"ze.looking-glass.enabled",
		"ze.gnmi.listen",
		"ze.gnmi.enabled",
		"ze.api-server.rest.listen",
		"ze.api-server.rest.enabled",
		"ze.api-server.grpc.listen",
		"ze.api-server.grpc.enabled",
		"ze.ssh.ephemeral",
		"ze.environment.web.server",
	} {
		t.Setenv(key, "")
	}
	env.ResetCache()
}

func makeDoctorWebTree(entries map[string][3]string) *config.Tree {
	tree := config.NewTree()
	web := tree.GetOrCreateContainer("environment").GetOrCreateContainer("web")
	web.Set("enabled", "true")
	for name, spec := range entries {
		entry := config.NewTree()
		entry.Set("ip", spec[0])
		entry.Set("port", spec[1])
		if spec[2] != "" {
			entry.Set("network-instance", spec[2])
		}
		web.AddListEntry("server", name, entry)
	}
	return tree
}

func recordDetailedProbes(t *testing.T, fn func(serviceListener) error) *[]serviceListener {
	t.Helper()
	var probed []serviceListener
	old := listenerProbe
	listenerProbe = func(l serviceListener) error {
		probed = append(probed, l)
		if fn != nil {
			return fn(l)
		}
		return nil
	}
	t.Cleanup(func() { listenerProbe = old })
	return &probed
}

// VALIDATES: spec-vrf-management-listeners AC-17 and AC-7 in ze doctor --
// when ze.web.listen is set and environment web configures entries only in
// mgmt, doctor probes the variable's address in mgmt (never the main router),
// and a probe refusal names "web in network instance mgmt" while default
// probes keep the bare service text unchanged.
// PREVENTS: ze doctor probing ze.web.listen in the default instance or ignoring
// listen variables altogether.
func TestDoctorListenersAC17KeepsSingleNamedInstance(t *testing.T) {
	clearDoctorListenEnv(t)
	t.Setenv("ze.web.listen", "192.0.2.50:4443")
	env.ResetCache()

	tree := makeDoctorWebTree(map[string][3]string{
		"oob": {"198.51.100.10", "3443", "mgmt"},
	})

	probed := recordDetailedProbes(t, func(l serviceListener) error {
		return bgpProbeRefusal(syscall.EADDRNOTAVAIL)
	})

	diags := checkListeners(tree, false)
	require.Len(t, *probed, 1)
	assert.Equal(t, "web", (*probed)[0].service)
	assert.Equal(t, "192.0.2.50", (*probed)[0].host)
	assert.Equal(t, "4443", (*probed)[0].port)
	assert.Equal(t, "mgmt", (*probed)[0].device)

	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorListenUnavailable, diags[0].Code)
	assert.Contains(t, diags[0].Message, "192.0.2.50:4443 for web in network instance mgmt")
}

// VALIDATES: spec-vrf-management-listeners AC-17 loopback refusal in ze doctor
// -- when ze.web.listen=127.0.0.1:3443 or ze.mcp.enabled=true resolves to a
// loopback address for a service configured only in mgmt, doctor emits an error
// diagnostic naming the variable and the fix, and performs zero bind probes
// (never probing or falling back to the main router).
// PREVENTS: ze doctor silently probing loopback in the main router when a
// listen or enabled variable collides with a named network instance.
func TestDoctorListenersAC17LoopbackInNamedInstanceEmitsErrorAndDoesNotProbe(t *testing.T) {
	t.Run("ze.web.listen loopback in mgmt", func(t *testing.T) {
		clearDoctorListenEnv(t)
		t.Setenv("ze.web.listen", "127.0.0.1:3443")
		env.ResetCache()

		tree := makeDoctorWebTree(map[string][3]string{
			"oob": {"198.51.100.10", "3443", "mgmt"},
		})

		probed := recordDetailedProbes(t, nil)
		diags := checkListeners(tree, false)

		assert.Empty(t, *probed, "doctor must not probe or fall back to main router on AC-17 loopback refusal")
		require.Len(t, diags, 1)
		assert.Equal(t, codeDoctorListenUnavailable, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityError, diags[0].Severity)
		assert.Contains(t, diags[0].Message, "ze.web.listen")
		assert.Contains(t, diags[0].Message, "127.0.0.1:3443")
		assert.Contains(t, diags[0].Message, "mgmt")
		assert.Equal(t, "use a non-loopback address in ze.web.listen, or unset ze.web.listen", diags[0].Fix)
	})

	t.Run("ze.mcp.enabled loopback in mgmt", func(t *testing.T) {
		clearDoctorListenEnv(t)
		t.Setenv("ze.mcp.enabled", "true")
		env.ResetCache()

		tree := config.NewTree()
		mcp := tree.GetOrCreateContainer("environment").GetOrCreateContainer("mcp")
		mcp.Set("enabled", "false")
		entry := config.NewTree()
		entry.Set("ip", "198.51.100.20")
		entry.Set("port", "8080")
		entry.Set("network-instance", "mgmt")
		mcp.AddListEntry("server", "oob", entry)

		probed := recordDetailedProbes(t, nil)
		diags := checkListeners(tree, false)

		assert.Empty(t, *probed, "doctor must not probe or fall back to main router when ze.mcp.enabled resolves loopback in mgmt")
		require.Len(t, diags, 1)
		assert.Equal(t, codeDoctorListenUnavailable, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityError, diags[0].Severity)
		assert.Contains(t, diags[0].Message, "ze.mcp.enabled")
		assert.Contains(t, diags[0].Message, "127.0.0.1:8080")
		assert.Contains(t, diags[0].Message, "mgmt")
		assert.Contains(t, diags[0].Fix, "unset ze.mcp.enabled")
	})
}

// VALIDATES: spec-vrf-management-listeners AC-18 in ze doctor -- when
// ze.web.listen is set and environment web configures entries in default and
// mgmt, doctor probes both configured entries (never the ignored variable) and
// emits doctor-listen-variable-ignored naming the variable and configured
// entries with the fix.
// PREVENTS: doctor probing the ignored variable or omitting
// doctor-listen-variable-ignored.
func TestDoctorListenersAC18MultiInstanceEmitsIgnoredWarningAndProbesConfigured(t *testing.T) {
	clearDoctorListenEnv(t)
	t.Setenv("ze.web.listen", "192.0.2.50:4443")
	env.ResetCache()

	tree := makeDoctorWebTree(map[string][3]string{
		"main": {"192.0.2.1", "3443", ""},
		"oob":  {"198.51.100.10", "3443", "mgmt"},
	})

	probed := recordDetailedProbes(t, nil)
	diags := checkListeners(tree, false)

	require.Len(t, *probed, 2)
	var seen []string
	for _, l := range *probed {
		assert.Equal(t, "web", l.service)
		seen = append(seen, l.device+":"+l.host+":"+l.port)
	}
	assert.ElementsMatch(t, []string{":192.0.2.1:3443", "mgmt:198.51.100.10:3443"}, seen)

	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorListenVariableIgnored, diags[0].Code)
	assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
	assert.Contains(t, diags[0].Message, "ze.web.listen")
	assert.Contains(t, diags[0].Message, "192.0.2.1:3443")
	assert.Contains(t, diags[0].Message, "198.51.100.10:3443 in network instance mgmt")
	assert.Contains(t, diags[0].Fix, "unset ze.web.listen")

	// Live daemon mode (daemonConfig=true) defers doctor-listen-variable-ignored
	// to checkServicesNotStarted so live `show doctor` reports it once even when
	// the running config differs from the zefs store tree.
	liveDiags := checkListeners(tree, true)
	assert.Empty(t, liveDiags, "live daemon checkListeners must not duplicate doctor-listen-variable-ignored")
}

// VALIDATES: spec-vrf-management-listeners AC-19 in ze doctor -- setting
// ze.environment.web.server moves the probed web entry out of mgmt into default
// without mutating the caller's tree, and CLI --web-listen wins over
// ze.web.listen while preserving mgmt.
// PREVENTS: doctor probing stale pre-override endpoints when AC-19 overrides
// are active.
func TestDoctorListenersAC19ListEntryOverrideAndCLIFlag(t *testing.T) {
	t.Run("ze.environment.web.server moves mgmt entry to default", func(t *testing.T) {
		clearDoctorListenEnv(t)
		t.Setenv("ze.environment.web.server", "mgmt ip 0.0.0.0 port 3443 network-instance default")
		env.ResetCache()

		tree := makeDoctorWebTree(map[string][3]string{
			"mgmt": {"0.0.0.0", "3443", "mgmt"},
		})

		probed := recordDetailedProbes(t, nil)
		diags := checkListeners(tree, false)
		assert.Empty(t, diags)
		require.Len(t, *probed, 1)
		assert.Equal(t, "web", (*probed)[0].service)
		assert.Equal(t, "0.0.0.0", (*probed)[0].host)
		assert.Equal(t, "3443", (*probed)[0].port)
		assert.Empty(t, (*probed)[0].device, "overridden entry must be probed in default instance")

		// Caller's tree must remain unmutated.
		orig, _ := tree.GetContainer("environment").GetContainer("web").GetList("server")["mgmt"].Get("network-instance")
		assert.Equal(t, "mgmt", orig)
	})

	t.Run("CLI --web-listen beats ze.web.listen and preserves mgmt", func(t *testing.T) {
		clearDoctorListenEnv(t)
		t.Setenv("ze.web.listen", "192.0.2.99:9999")
		env.ResetCache()
		env.SetCLI("ze.web.listen", "192.0.2.55:4443")

		tree := makeDoctorWebTree(map[string][3]string{
			"oob": {"198.51.100.10", "3443", "mgmt"},
		})

		probed := recordDetailedProbes(t, nil)
		diags := checkListeners(tree, false)
		assert.Empty(t, diags)
		require.Len(t, *probed, 1)
		assert.Equal(t, "192.0.2.55", (*probed)[0].host)
		assert.Equal(t, "4443", (*probed)[0].port)
		assert.Equal(t, "mgmt", (*probed)[0].device)
	})
}
