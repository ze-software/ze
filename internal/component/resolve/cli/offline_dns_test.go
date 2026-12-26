// Design: docs/architecture/resolve.md -- offline CLI DNS precedence and validation tests
// Design: docs/architecture/config/environment.md -- CLI > env (dot > underscore) > config precedence
// Related: offline_dns.go -- ResolveOfflineNameServers, InitOfflineDNS, ValidateServerIPFlag

package cli

import (
	"bytes"
	"context"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
)

func newTestCaptureLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
}

func writeTestZeConf(t *testing.T, dir, filename, body string) string {
	t.Helper()
	p := filepath.Join(dir, filename)
	require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	return p
}

// VALIDATES: spec-names-never-through-resolv-conf AC-9, AC-10, AC-26, AC-30 --
// offline CLI DNS server resolution enforces strict CLI > env (dot > underscore)
// > standard local ze.conf precedence, emits WARN on overlapping env spellings,
// emits INFO on cross-layer overrides, refuses hostnames as DNS servers with an
// IP address in the fix, and renders the final ze resolve irr/peeringdb fix lines.
// PREVENTS: offline CLI commands silently using /etc/resolv.conf, inverting
// precedence, accepting hostnames as DNS servers, or omitting --system-name-server
// in ze resolve irr/peeringdb fixes when no DNS server is available.
func TestCLIDNSPrecedence(t *testing.T) {
	t.Cleanup(env.ClearCLI)
	t.Cleanup(env.ResetCache)

	t.Run("local ze.conf via ze.config.dir and ze.config.file", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()

		cfgDir := t.TempDir()
		writeTestZeConf(t, cfgDir, "ze.conf", "system {\n    name-server 192.0.2.53 {\n        source-address auto;\n    }\n    name-server 2001:db8::53 {\n        source-address auto;\n    }\n}\n")
		t.Setenv("ze.config.dir", cfgDir)
		env.ResetCache()

		var logs bytes.Buffer
		res, err := ResolveOfflineNameServers(OfflineDNSOptions{Logger: newTestCaptureLogger(&logs)})
		require.NoError(t, err)
		assert.Equal(t, offlineLayerConfig, res.Source)
		require.Len(t, res.Servers, 2)
		assert.Equal(t, "192.0.2.53", res.Servers[0].Address)
		assert.Equal(t, "2001:db8::53", res.Servers[1].Address)
		assert.Empty(t, logs.String())

		// --config-file / ze.config.file overrides ze.config.dir.
		altDir := t.TempDir()
		altConf := writeTestZeConf(t, altDir, "custom.conf", "system {\n    name-server 198.51.100.53 {\n        source-address auto;\n    }\n}\n")
		env.SetCLI("ze.config.file", altConf)
		res, err = ResolveOfflineNameServers(OfflineDNSOptions{Logger: newTestCaptureLogger(&logs)})
		require.NoError(t, err)
		assert.Equal(t, offlineLayerConfig, res.Source)
		require.Len(t, res.Servers, 1)
		assert.Equal(t, "198.51.100.53", res.Servers[0].Address)
	})

	t.Run("env underscore beats local ze.conf with INFO log", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()

		cfgDir := t.TempDir()
		writeTestZeConf(t, cfgDir, "ze.conf", "system {\n    name-server 192.0.2.53 {\n        source-address auto;\n    }\n}\n")
		t.Setenv("ze.config.dir", cfgDir)
		t.Setenv("ZE_SYSTEM_NAME_SERVER", "198.51.100.53 source-address auto")
		env.ResetCache()

		var logs bytes.Buffer
		res, err := ResolveOfflineNameServers(OfflineDNSOptions{Logger: newTestCaptureLogger(&logs)})
		require.NoError(t, err)
		assert.Equal(t, offlineLayerEnv, res.Source)
		require.Len(t, res.Servers, 1)
		assert.Equal(t, "198.51.100.53", res.Servers[0].Address)
		assert.Contains(t, logs.String(), "level=INFO")
		assert.Contains(t, logs.String(), "winning_layer=env")
		assert.Contains(t, logs.String(), "overridden_layer=config")
		assert.NotContains(t, logs.String(), "level=WARN")
	})

	t.Run("env dot beats env underscore and emits WARN overlap", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()

		t.Setenv("ZE_SYSTEM_NAME_SERVER", "198.51.100.53 source-address auto")
		t.Setenv("ze.system.name-server", "203.0.113.53")
		env.ResetCache()

		var logs bytes.Buffer
		res, err := ResolveOfflineNameServers(OfflineDNSOptions{Logger: newTestCaptureLogger(&logs)})
		require.NoError(t, err)
		assert.Equal(t, offlineLayerEnv, res.Source)
		require.Len(t, res.Servers, 1)
		assert.Equal(t, "203.0.113.53", res.Servers[0].Address)
		assert.Equal(t, network.SourceAddressAuto(), res.Servers[0].Source)
		assert.Contains(t, logs.String(), "level=WARN")
		assert.Contains(t, logs.String(), diagnostic.CodeDoctorEnvKeyOverlap)
		assert.Contains(t, logs.String(), "ZE_SYSTEM_NAME_SERVER")
	})

	t.Run("CLI beats env dot and local ze.conf with INFO logs", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()

		cfgDir := t.TempDir()
		writeTestZeConf(t, cfgDir, "ze.conf", "system {\n    name-server 192.0.2.53 {\n        source-address auto;\n    }\n}\n")
		t.Setenv("ze.config.dir", cfgDir)
		t.Setenv("ze.system.name-server", "198.51.100.53 source-address auto")
		env.ResetCache()
		env.SetCLI("ze.system.name-server", "203.0.113.53 source-address auto, 2001:db8::53 source-address auto")

		var logs bytes.Buffer
		res, err := ResolveOfflineNameServers(OfflineDNSOptions{Logger: newTestCaptureLogger(&logs)})
		require.NoError(t, err)
		assert.Equal(t, offlineLayerCLI, res.Source)
		require.Len(t, res.Servers, 2)
		assert.Equal(t, "203.0.113.53", res.Servers[0].Address)
		assert.Equal(t, "2001:db8::53", res.Servers[1].Address)
		assert.Contains(t, logs.String(), "winning_layer=cli")
		assert.Contains(t, logs.String(), "overridden_layer=env")
		assert.Contains(t, logs.String(), "overridden_layer=config")
	})

	t.Run("hostname DNS server refused everywhere with IP in fix", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()
		env.ResetCache()

		env.SetCLI("ze.system.name-server", "dns.example.net")
		_, err := ResolveOfflineNameServers(OfflineDNSOptions{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "192.0.2.53")

		env.ClearCLI()
		t.Setenv("ze.system.name-server", "dns.example.net")
		env.ResetCache()
		_, err = ResolveOfflineNameServers(OfflineDNSOptions{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "192.0.2.53")

		// ze resolve dns --server dns.example.net refuses with IP in fix.
		code, _, stderr := captureRun("dns", "--server", "dns.example.net", "a", "example.com")
		assert.Equal(t, exitError, code)
		assert.Contains(t, stderr, "192.0.2.53")
		assert.NotContains(t, stderr, "fix: ze resolve dns --server dns.example.net")

		// ze resolve cymru --zone asn.cymru.com --dns-server dns.example.net refuses with IP in fix.
		code, _, stderr = captureRun("cymru", "--zone", "asn.cymru.com", "--dns-server", "dns.example.net", "asn-name", "65001")
		assert.Equal(t, exitError, code)
		assert.Contains(t, stderr, "192.0.2.53")
		assert.NotContains(t, stderr, "--dns-server dns.example.net")
	})

	t.Run("ze resolve dns falls back to --system-name-server when --server omitted", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()
		env.ResetCache()

		addr := startFakeDNS(t)
		env.SetCLI("ze.system.name-server", addr)

		code, stdout, stderr := captureRun("dns", "a", "example.com")
		require.Equal(t, exitOK, code, "stderr: %s", stderr)
		assert.Contains(t, stdout, "192.0.2.1")
	})

	t.Run("ze resolve irr and peeringdb refusal fixes reflect DNS availability", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()
		t.Setenv("ze.config.dir", t.TempDir())
		env.ResetCache()

		code, _, stderr := captureRun("irr", "as-set", "AS-EXAMPLE")
		assert.Equal(t, exitError, code)
		assert.Contains(t, stderr, `ze --system-name-server "192.0.2.53 source-address auto" resolve irr --server whois.radb.net as-set AS-EXAMPLE`)

		code, _, stderr = captureRun("peeringdb", "as-set", "65001")
		assert.Equal(t, exitError, code)
		assert.Contains(t, stderr, `ze --system-name-server "192.0.2.53 source-address auto" resolve peeringdb --url https://www.peeringdb.com as-set 65001`)

		// Once --system-name-server supplies a DNS server, omit it from the fix.
		env.SetCLI("ze.system.name-server", "192.0.2.53 source-address auto")
		code, _, stderr = captureRun("irr", "as-set", "AS-EXAMPLE")
		assert.Equal(t, exitError, code)
		assert.Contains(t, stderr, "fix: ze resolve irr --server whois.radb.net as-set AS-EXAMPLE")

		code, _, stderr = captureRun("peeringdb", "as-set", "65001")
		assert.Equal(t, exitError, code)
		assert.Contains(t, stderr, "fix: ze resolve peeringdb --url https://www.peeringdb.com as-set 65001")
	})

	t.Run("InitOfflineDNS registers refusal when no server exists and client when configured", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()
		t.Setenv("ze.config.dir", t.TempDir())
		env.ResetCache()

		cleanup, err := InitOfflineDNS(OfflineDNSOptions{
			OfflineCommand:        "cli --host router1.example.net",
			OfflineAddressCommand: "ze cli --host 192.0.2.1",
		})
		require.NoError(t, err)
		defer cleanup()

		assert.Nil(t, network.CurrentDNSClient())
		_, lookupErr := network.LookupHost(context.Background(), "router1.example.net")
		require.Error(t, lookupErr)
		assert.Contains(t, lookupErr.Error(), "ze cli --host 192.0.2.1")
		assert.Contains(t, lookupErr.Error(), `ze --system-name-server "192.0.2.53 source-address auto" cli --host router1.example.net`)
		assert.Contains(t, lookupErr.Error(), "ze config import-host-dns")

		// With a fake DNS server in CLI layer, LookupHost resolves through it.
		addr := startFakeDNS(t)
		env.SetCLI("ze.system.name-server", addr)
		cleanup2, err := InitOfflineDNS(OfflineDNSOptions{})
		require.NoError(t, err)
		defer cleanup2()

		assert.NotNil(t, network.CurrentDNSClient())
		ips, lookupErr := network.LookupHost(context.Background(), "example.com")
		require.NoError(t, lookupErr)
		assert.Contains(t, ips, netip.MustParseAddr("192.0.2.1"))
	})
}
