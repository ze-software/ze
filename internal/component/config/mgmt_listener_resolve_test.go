// Design: docs/architecture/config/environment.md -- one listener resolver for start, reload, doctor, and listen variables
// Related: mgmt_listener_resolve.go -- ResolveManagementServiceListeners, ResolveAllManagementListeners

package config

import (
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

func clearMgmtListenEnvForTest(t *testing.T) {
	t.Helper()
	t.Cleanup(env.ClearCLI)
	t.Cleanup(env.ResetCache)
	env.ClearCLI()
	for _, key := range []string{
		"ze.web.listen",
		"ze.web.enabled",
		"ze.looking-glass.listen",
		"ze.looking-glass.enabled",
		"ze.gnmi.listen",
		"ze.gnmi.enabled",
		"ze.mcp.listen",
		"ze.mcp.enabled",
		"ze.api-server.rest.listen",
		"ze.api-server.rest.enabled",
		"ze.api-server.grpc.listen",
		"ze.api-server.grpc.enabled",
		"ze.ssh.ephemeral",
	} {
		t.Setenv(key, "")
	}
	env.ResetCache()
}

func makeMgmtTestTree(blockPath, enabled string, entries []vrfnet.Endpoint) *Tree {
	tree := NewTree()
	cur := tree
	for step := range strings.SplitSeq(blockPath, "/") {
		cur = cur.GetOrCreateContainer(step)
	}
	if enabled != "" {
		cur.Set("enabled", enabled)
	}
	for i, ep := range entries {
		host, port, err := net.SplitHostPort(ep.Address())
		if err != nil {
			host = ep.Address()
		}
		entry := NewTree()
		entry.Set("ip", host)
		if port != "" {
			entry.Set("port", port)
		}
		if dev := ep.Device(); dev != "" {
			entry.Set("network-instance", dev)
		}
		name := "s" + string(rune('a'+i))
		cur.AddListEntry("server", name, entry)
	}
	return tree
}

func mustMgmtTestEndpoint(t *testing.T, instance, addr string) vrfnet.Endpoint {
	t.Helper()
	ep, err := mgmtEndpointWithInstance(instance, addr)
	require.NoError(t, err)
	return ep
}

// VALIDATES: AC-17 and AC-18 in the single shared management listener resolver
// (config.ResolveManagementServiceListeners): a listen variable preserves a
// single configured network-instance, refuses loopback in a named instance
// naming the variable and fix, and returns an IgnoredListenVariable warning
// under doctor-listen-variable-ignored when configured entries span two or
// more instances.
// PREVENTS: hub and doctor diverging on listen-variable resolution, or a
// listen variable opening a VRF service in the main router.
func TestResolveManagementListenersAC17AndAC18(t *testing.T) {
	t.Run("single named instance keeps instance", func(t *testing.T) {
		clearMgmtListenEnvForTest(t)
		t.Setenv("ze.web.listen", "192.0.2.50:4443")
		env.ResetCache()

		tree := makeMgmtTestTree(mgmtBlockWeb, configTrue, []vrfnet.Endpoint{
			mustMgmtTestEndpoint(t, "mgmt", "198.51.100.10:3443"),
		})
		res, err := ResolveManagementServiceListeners(MgmtServiceWeb, tree, ManagementListenerResolveInputs{ReadOnly: true})
		require.NoError(t, err)
		assert.Nil(t, res.Ignored)
		assert.Equal(t, []vrfnet.Endpoint{mustMgmtTestEndpoint(t, "mgmt", "192.0.2.50:4443")}, res.Endpoints)
	})

	t.Run("loopback in named instance refused with variable and fix", func(t *testing.T) {
		clearMgmtListenEnvForTest(t)
		t.Setenv("ze.web.listen", "127.0.0.1:3443")
		env.ResetCache()

		tree := makeMgmtTestTree(mgmtBlockWeb, configTrue, []vrfnet.Endpoint{
			mustMgmtTestEndpoint(t, "mgmt", "198.51.100.10:3443"),
		})
		res, err := ResolveManagementServiceListeners(MgmtServiceWeb, tree, ManagementListenerResolveInputs{ReadOnly: true})
		require.Error(t, err)
		assert.Empty(t, res.Endpoints)
		assert.Contains(t, err.Error(), "ze.web.listen")
		assert.Contains(t, err.Error(), "mgmt")
		assert.Contains(t, err.Error(), "use a non-loopback address in ze.web.listen, or unset ze.web.listen")
	})

	t.Run("ze.mcp.enabled loopback in named instance refused", func(t *testing.T) {
		clearMgmtListenEnvForTest(t)
		t.Setenv("ze.mcp.enabled", "true")
		env.ResetCache()

		tree := makeMgmtTestTree(mgmtBlockMCP, configFalse, []vrfnet.Endpoint{
			mustMgmtTestEndpoint(t, "mgmt", "198.51.100.20:8080"),
		})
		res, err := ResolveManagementServiceListeners(MgmtServiceMCP, tree, ManagementListenerResolveInputs{ReadOnly: true})
		require.Error(t, err)
		assert.Empty(t, res.Endpoints)
		assert.Contains(t, err.Error(), "ze.mcp.enabled")
		assert.Contains(t, err.Error(), "mgmt")
		assert.Contains(t, err.Error(), "unset ze.mcp.enabled")
	})

	t.Run("multi-instance entries ignore variable and emit doctor-listen-variable-ignored", func(t *testing.T) {
		clearMgmtListenEnvForTest(t)
		t.Setenv("ze.web.listen", "192.0.2.50:4443")
		env.ResetCache()

		configured := []vrfnet.Endpoint{
			mustMgmtTestEndpoint(t, "", "192.0.2.1:3443"),
			mustMgmtTestEndpoint(t, "mgmt", "198.51.100.10:3443"),
		}
		tree := makeMgmtTestTree(mgmtBlockWeb, configTrue, configured)
		res, err := ResolveManagementServiceListeners(MgmtServiceWeb, tree, ManagementListenerResolveInputs{ReadOnly: true})
		require.NoError(t, err)
		assert.Equal(t, configured, res.Endpoints)
		require.NotNil(t, res.Ignored)

		diag := res.Ignored.Diagnostic()
		assert.Equal(t, CodeDoctorListenVariableIgnored, diag.Code)
		assert.Equal(t, diagnostic.SeverityWarning, diag.Severity)
		assert.Contains(t, diag.Message, "ze.web.listen")
		assert.Contains(t, diag.Message, "192.0.2.1:3443")
		assert.Contains(t, diag.Message, "198.51.100.10:3443")
		assert.Contains(t, diag.Fix, "unset ze.web.listen")
	})
}

// VALIDATES: AC-19 part 2 -- the derived CLI option of ze.web.listen
// (--web-listen, recorded in the CLI override layer via env.SetCLI) wins over
// the ze.web.listen OS environment variable while obeying AC-17 (single
// instance preservation and loopback refusal) and AC-18 (multi-instance
// ignore).
// PREVENTS: --web-listen losing to ze.web.listen or bypassing the AC-17/AC-18
// instance-preservation rules.
func TestResolveManagementListenersCLIFlagBeatsEnvAndKeepsInstance(t *testing.T) {
	t.Run("CLI --web-listen wins over env ze.web.listen and keeps mgmt", func(t *testing.T) {
		clearMgmtListenEnvForTest(t)
		t.Setenv("ze.web.listen", "192.0.2.99:9999")
		env.ResetCache()
		env.SetCLI("ze.web.listen", "192.0.2.55:4443")

		tree := makeMgmtTestTree(mgmtBlockWeb, configTrue, []vrfnet.Endpoint{
			mustMgmtTestEndpoint(t, "mgmt", "198.51.100.10:3443"),
		})
		res, err := ResolveManagementServiceListeners(MgmtServiceWeb, tree, ManagementListenerResolveInputs{ReadOnly: true})
		require.NoError(t, err)
		assert.Nil(t, res.Ignored)
		assert.Equal(t, []vrfnet.Endpoint{mustMgmtTestEndpoint(t, "mgmt", "192.0.2.55:4443")}, res.Endpoints)
	})

	t.Run("CLI --web-listen loopback in mgmt refused naming flag", func(t *testing.T) {
		clearMgmtListenEnvForTest(t)
		t.Setenv("ze.web.listen", "192.0.2.99:9999")
		env.ResetCache()
		env.SetCLI("ze.web.listen", "127.0.0.1:4443")

		tree := makeMgmtTestTree(mgmtBlockWeb, configTrue, []vrfnet.Endpoint{
			mustMgmtTestEndpoint(t, "mgmt", "198.51.100.10:3443"),
		})
		res, err := ResolveManagementServiceListeners(MgmtServiceWeb, tree, ManagementListenerResolveInputs{ReadOnly: true})
		require.Error(t, err)
		assert.Empty(t, res.Endpoints)
		assert.Contains(t, err.Error(), "--web-listen")
		assert.Contains(t, err.Error(), "mgmt")
		assert.Contains(t, err.Error(), "omit --web-listen")
	})

	t.Run("CLI --web-listen ignored across multiple instances", func(t *testing.T) {
		clearMgmtListenEnvForTest(t)
		t.Setenv("ze.web.listen", "192.0.2.99:9999")
		env.ResetCache()
		env.SetCLI("ze.web.listen", "192.0.2.55:4443")

		configured := []vrfnet.Endpoint{
			mustMgmtTestEndpoint(t, "", "192.0.2.1:3443"),
			mustMgmtTestEndpoint(t, "mgmt", "198.51.100.10:3443"),
		}
		tree := makeMgmtTestTree(mgmtBlockWeb, configTrue, configured)
		res, err := ResolveManagementServiceListeners(MgmtServiceWeb, tree, ManagementListenerResolveInputs{ReadOnly: true})
		require.NoError(t, err)
		assert.Equal(t, configured, res.Endpoints)
		require.NotNil(t, res.Ignored)
		assert.Contains(t, res.Ignored.Message, "--web-listen")
		assert.Contains(t, res.Ignored.Fix, "omit --web-listen")
	})
}
