// Design: docs/architecture/config/syntax.md -- stored config edit uses ze-cli while -f and --backup stay offline.

package cli

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"charm.land/ssh"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"

	editor "github.com/ze-software/ze/internal/component/cli"
	clilocal "github.com/ze-software/ze/internal/component/cli/localclient"
	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-2, AC-5 -- live stored `ze config edit` routes through
// ze-cli with Mode="edit" and ConfigName=basename, fails closed with a 3-part
// opererr naming `ze ssh` (0 shell PTYs) when unsupported, and leaves -f and
// --backup offline editors untouched.
// PREVENTS: silent fallback of live stored `ze config edit` to SSH shell PTY
// or accidental routing of -f / --backup through ze-cli.
func TestStoredConfigEditUsesLocalRender(t *testing.T) {
	t.Run("stored_edit_passes_edit_mode_and_basename", func(t *testing.T) {
		var listenCfg net.ListenConfig
		listener, err := listenCfg.Listen(t.Context(), "tcp4", "127.0.0.1:0")
		require.NoError(t, err)
		t.Cleanup(func() { _ = listener.Close() })

		host, port, err := net.SplitHostPort(listener.Addr().String())
		require.NoError(t, err)

		t.Setenv("ze.ssh.host", host)
		t.Setenv("ze.ssh.port", port)
		t.Setenv("ze.ssh.username", "operator")
		t.Setenv("ze.ssh.password", "edit-pass")
		t.Setenv("ze.config.dir", t.TempDir())
		env.ResetCache()
		t.Cleanup(env.ResetCache)

		saved := runStoredLocalSession
		t.Cleanup(func() { runStoredLocalSession = saved })

		var calls int
		var gotCreds sshclient.Credentials
		var gotOpts clilocal.LocalSessionOptions
		runStoredLocalSession = func(_ context.Context, creds sshclient.Credentials, opts clilocal.LocalSessionOptions) error {
			calls++
			gotCreds = creds
			gotOpts = opts
			return nil
		}

		code := runStoredEditor("/var/lib/ze/edge-router.conf", "operator", nil)
		assert.Equal(t, exitOK, code)
		assert.Equal(t, 1, calls)
		assert.Equal(t, host, gotCreds.Host)
		assert.Equal(t, port, gotCreds.Port)
		assert.Equal(t, sshclient.CLIModeEdit, gotOpts.Mode)
		assert.Equal(t, "edge-router.conf", gotOpts.ConfigName)
	})

	t.Run("legacy_router_fails_closed_naming_ze_ssh", func(t *testing.T) {
		_, key, err := ed25519.GenerateKey(rand.Reader)
		require.NoError(t, err)
		signer, err := gossh.NewSignerFromKey(key)
		require.NoError(t, err)

		var logins, shells atomic.Int32
		server := &ssh.Server{
			HostSigners: []ssh.Signer{signer},
			PasswordHandler: func(ctx ssh.Context, password string) bool {
				logins.Add(1)
				return ctx.User() == "operator" && password == "edit-pass"
			},
			Handler: func(s ssh.Session) {
				shells.Add(1)
				t.Errorf("legacy router opened unexpected fallback shell PTY")
			},
		}
		var listenCfg net.ListenConfig
		listener, err := listenCfg.Listen(t.Context(), "tcp4", "127.0.0.1:0")
		require.NoError(t, err)
		done := make(chan error, 1)
		go func() { done <- server.Serve(listener) }()
		t.Cleanup(func() {
			_ = server.Close()
			_ = listener.Close()
			if serveErr := <-done; !errors.Is(serveErr, ssh.ErrServerClosed) {
				t.Errorf("SSH listener: %v", serveErr)
			}
		})

		host, port, err := net.SplitHostPort(listener.Addr().String())
		require.NoError(t, err)

		t.Setenv("ze.ssh.host", host)
		t.Setenv("ze.ssh.port", port)
		t.Setenv("ze.ssh.username", "operator")
		t.Setenv("ze.ssh.password", "edit-pass")
		t.Setenv("ze.config.dir", t.TempDir())
		env.ResetCache()
		t.Cleanup(env.ResetCache)

		code, stderr := captureStderr(t, func() int {
			return runStoredEditor("/var/lib/ze/router.conf", "operator", nil)
		})
		assert.Equal(t, exitError, code)
		assert.Equal(t, int32(1), logins.Load())
		assert.Equal(t, int32(0), shells.Load())

		parsed, parseErr := opererr.FromRendered(strings.TrimPrefix(strings.TrimSpace(stderr), "error: "))
		require.NoError(t, parseErr, "stderr should be a 3-part opererr: %q", stderr)
		assert.Contains(t, parsed.Fix(), "ze ssh")
	})

	t.Run("backup_mode_stays_offline_without_local_session", func(t *testing.T) {
		backupPath := newBackupArtifact(t)
		t.Setenv("ZE_CONFIG_DIR", t.TempDir())
		t.Setenv("HOME", t.TempDir())

		savedLocal := runStoredLocalSession
		t.Cleanup(func() { runStoredLocalSession = savedLocal })
		runStoredLocalSession = func(context.Context, sshclient.Credentials, clilocal.LocalSessionOptions) error {
			t.Fatal("--backup must stay offline and never invoke runStoredLocalSession")
			return nil
		}

		savedBackup := runBackupSession
		t.Cleanup(func() { runBackupSession = savedBackup })
		backupCalled := false
		runBackupSession = func(ed *editor.Editor) int {
			backupCalled = true
			require.NoError(t, ed.Close())
			return exitOK
		}

		code := cmdEditWithStorage(nil, []string{"--backup", backupPath, "router.conf"})
		assert.Equal(t, exitOK, code)
		assert.True(t, backupCalled)
	})

	t.Run("loose_file_mode_never_invokes_local_session", func(t *testing.T) {
		looseDir := t.TempDir()
		looseFile := filepath.Join(looseDir, "loose.conf")
		require.NoError(t, os.WriteFile(looseFile, []byte("bgp {\n  router-id 192.0.2.1;\n}\n"), 0o600))

		t.Setenv("ZE_CONFIG_DIR", t.TempDir())
		env.ResetCache()
		t.Cleanup(env.ResetCache)

		savedLocal := runStoredLocalSession
		t.Cleanup(func() { runStoredLocalSession = savedLocal })
		runStoredLocalSession = func(context.Context, sshclient.Credentials, clilocal.LocalSessionOptions) error {
			t.Fatal("-f loose file mode must stay offline and never invoke runStoredLocalSession")
			return nil
		}

		ed, err := openEditableConfig(nil, looseFile)
		require.NoError(t, err)
		defer ed.Close() //nolint:errcheck // Test cleanup.
		assert.Equal(t, looseFile, ed.OriginalPath())
	})
}
