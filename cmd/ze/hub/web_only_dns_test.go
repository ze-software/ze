//go:build ze_web

// Design: docs/architecture/resolve.md -- web-only DNS resolver configuration and refusal tests
// Related: service_web.go -- configureWebOnlyDNS

package hub

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
)

// VALIDATES: spec-names-never-through-resolv-conf AC-29 -- ze start --web-only
// configures its DNS client from --system-name-server > ze.system.name-server /
// ZE_SYSTEM_NAME_SERVER > local ze.conf, and registers no DNS client plus the
// offline refusal when no server exists.
// PREVENTS: web-only mode reading /etc/resolv.conf, ignoring --system-name-server
// or local ze.conf, or failing to register a refusal when zero servers exist.
func TestWebOnlyDNSConfiguration(t *testing.T) {
	t.Cleanup(env.ClearCLI)
	t.Cleanup(env.ResetCache)

	t.Run("no server registers nil DNS client and offline refusal", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()
		t.Setenv("ze.config.dir", t.TempDir())
		env.ResetCache()

		resolvers, unwatch := newWebOnlyResolvers()
		defer resolvers.Close()
		defer unwatch()
		require.NoError(t, system.ProcessResolvers().Configure("", nil, system.DefaultRouterDNSSource()))

		cleanup, err := configureWebOnlyDNS(nil, resolvers)
		require.NoError(t, err)
		defer cleanup()

		assert.Nil(t, network.CurrentDNSClient())
		assert.Empty(t, resolvers.DNS.Servers())

		_, lookupErr := network.LookupHost(context.Background(), "router1.example.net")
		require.Error(t, lookupErr)
		assert.Contains(t, lookupErr.Error(), "no DNS server is configured")
		assert.Contains(t, lookupErr.Error(), `ze --system-name-server "192.0.2.53 source-address auto" start --web-only`)
		assert.Contains(t, lookupErr.Error(), "ze config import-host-dns")
	})

	t.Run("local ze.conf and CLI override register DNS client", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()

		cfgDir := t.TempDir()
		require.NoError(t, os.WriteFile(
			filepath.Join(cfgDir, "ze.conf"),
			[]byte("system {\n    name-server 192.0.2.53 {\n        source-address auto;\n    }\n}\n"),
			0o600,
		))
		t.Setenv("ze.config.dir", cfgDir)
		env.ResetCache()

		resolvers, unwatch := newWebOnlyResolvers()
		defer resolvers.Close()
		defer unwatch()
		require.NoError(t, system.ProcessResolvers().Configure("", nil, system.DefaultRouterDNSSource()))

		cleanup, err := configureWebOnlyDNS(nil, resolvers)
		require.NoError(t, err)
		defer cleanup()

		assert.NotNil(t, network.CurrentDNSClient())
		assert.Equal(t, []string{"192.0.2.53:53"}, resolvers.DNS.Servers())

		// --system-name-server overrides local ze.conf.
		env.SetCLI("ze.system.name-server", "198.51.100.53 source-address auto")
		cleanup2, err := configureWebOnlyDNS(nil, resolvers)
		require.NoError(t, err)
		defer cleanup2()

		assert.NotNil(t, network.CurrentDNSClient())
		assert.Equal(t, []string{"198.51.100.53:53"}, resolvers.DNS.Servers())
	})
}
