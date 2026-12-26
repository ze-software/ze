// Design: docs/architecture/resolve.md -- unit tests for ze config import-host-dns
// Design: docs/architecture/config/syntax.md -- config import-host-dns command
// Related: import_host_dns.go -- cmdImportHostDNS, runImportHostDNS

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/env"
)

func writeTempResolvConf(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "resolv.conf")
	require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	return p
}

// VALIDATES: spec-names-never-through-resolv-conf AC-37 -- ze config
// import-host-dns is registered in subcommandHandlers, warns on loopback stub
// addresses (127.0.0.53, 127.0.0.1, ::1) without writing them, supports
// --dry-run without modifying disk, writes valid non-loopback IPs through the
// YANG/set path atomically, and locates target ze.conf via --config-file /
// ze.config.file and --config-dir / ze.config.dir.
// PREVENTS: loopback stub resolvers being silently imported as router DNS
// servers, --dry-run mutating files, or non-atomic/unvalidated config writes.
func TestConfigImportHostDNS(t *testing.T) {
	t.Cleanup(env.ClearCLI)
	t.Cleanup(env.ResetCache)

	_, registered := subcommandHandlers["import-host-dns"]
	require.True(t, registered, "import-host-dns must be registered in subcommandHandlers")

	t.Run("dry-run warns on loopback stubs and writes nothing", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()

		cfgDir := t.TempDir()
		t.Setenv("ze.config.dir", cfgDir)
		env.ResetCache()

		resolv := writeTempResolvConf(t, strings.Join([]string{
			"# systemd-resolved stub",
			"nameserver 127.0.0.53",
			"nameserver 127.0.0.1",
			"nameserver ::1",
			"nameserver 192.0.2.53 # primary",
			"nameserver 2001:db8::53",
			"search example.net",
		}, "\n")+"\n")

		var out, errOut bytes.Buffer
		code := runImportHostDNS(resolv, []string{"--dry-run"}, &out, &errOut)
		require.Equal(t, exitOK, code, "stderr: %s", errOut.String())

		// Loopback addresses emitted warnings to stderr and were not planned.
		assert.Contains(t, errOut.String(), "127.0.0.53")
		assert.Contains(t, errOut.String(), "127.0.0.1")
		assert.Contains(t, errOut.String(), "::1")
		assert.Contains(t, out.String(), "dry-run:")
		assert.Contains(t, out.String(), "192.0.2.53")
		assert.Contains(t, out.String(), "2001:db8::53")
		assert.NotContains(t, out.String(), "127.0.0.53")

		// Nothing written to disk under --dry-run.
		_, statErr := os.Stat(filepath.Join(cfgDir, "ze.conf"))
		assert.ErrorIs(t, statErr, os.ErrNotExist)
	})

	t.Run("atomic YANG write via ze.config.dir", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()

		cfgDir := t.TempDir()
		t.Setenv("ze.config.dir", cfgDir)
		env.ResetCache()

		resolv := writeTempResolvConf(t, "nameserver 127.0.0.53\nnameserver 192.0.2.53\nnameserver 2001:db8::53\n")

		var out, errOut bytes.Buffer
		code := runImportHostDNS(resolv, nil, &out, &errOut)
		require.Equal(t, exitOK, code, "stderr: %s", errOut.String())
		assert.Contains(t, errOut.String(), "127.0.0.53")

		target := filepath.Join(cfgDir, "ze.conf")
		data, err := os.ReadFile(target)
		require.NoError(t, err)

		// Verify no leftover atomic temp files in cfgDir.
		entries, err := os.ReadDir(cfgDir)
		require.NoError(t, err)
		require.Len(t, entries, 1)
		assert.Equal(t, "ze.conf", entries[0].Name())

		// Verify the written file parses cleanly through YANG and contains both servers with source-address auto.
		tree, err := config.ParseTreeForValidation(string(data))
		require.NoError(t, err)
		sys := tree.GetContainer("system")
		require.NotNil(t, sys)
		ns := sys.GetListOrdered("name-server")
		require.Len(t, ns, 2)
		assert.Equal(t, "192.0.2.53", sys.ListEntryKey("name-server", ns[0].Key))
		src0, ok0 := ns[0].Value.Get("source-address")
		assert.True(t, ok0)
		assert.Equal(t, "auto", src0)
		assert.Equal(t, "2001:db8::53", sys.ListEntryKey("name-server", ns[1].Key))
		src1, ok1 := ns[1].Value.Get("source-address")
		assert.True(t, ok1)
		assert.Equal(t, "auto", src1)
		assert.NotContains(t, string(data), "127.0.0.53")
	})

	t.Run("targets explicit --config-file and ze.config.file", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()

		resolv := writeTempResolvConf(t, "nameserver 198.51.100.53\n")

		// 1. ze.config.file env var.
		envTarget := filepath.Join(t.TempDir(), "env-ze.conf")
		t.Setenv("ze.config.file", envTarget)
		env.ResetCache()

		var out, errOut bytes.Buffer
		code := runImportHostDNS(resolv, nil, &out, &errOut)
		require.Equal(t, exitOK, code, "stderr: %s", errOut.String())
		data, err := os.ReadFile(envTarget)
		require.NoError(t, err)
		assert.Contains(t, string(data), "198.51.100.53")

		// 2. --config-file CLI layer overrides ze.config.file.
		cliTarget := filepath.Join(t.TempDir(), "cli-ze.conf")
		env.SetCLI("ze.config.file", cliTarget)

		out.Reset()
		errOut.Reset()
		code = runImportHostDNS(resolv, nil, &out, &errOut)
		require.Equal(t, exitOK, code, "stderr: %s", errOut.String())
		data, err = os.ReadFile(cliTarget)
		require.NoError(t, err)
		assert.Contains(t, string(data), "198.51.100.53")
	})

	t.Run("loopback-only resolv.conf warns and refuses without writing", func(t *testing.T) {
		t.Cleanup(env.ClearCLI)
		t.Cleanup(env.ResetCache)
		env.ClearCLI()

		cfgDir := t.TempDir()
		t.Setenv("ze.config.dir", cfgDir)
		env.ResetCache()

		resolv := writeTempResolvConf(t, "nameserver 127.0.0.53\nnameserver ::1\n")

		var out, errOut bytes.Buffer
		code := runImportHostDNS(resolv, nil, &out, &errOut)
		assert.Equal(t, exitError, code)
		assert.Contains(t, errOut.String(), "127.0.0.53")
		assert.Contains(t, errOut.String(), "no usable non-loopback nameservers")

		_, statErr := os.Stat(filepath.Join(cfgDir, "ze.conf"))
		assert.ErrorIs(t, statErr, os.ErrNotExist)
	})
}
