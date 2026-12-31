// Design: docs/architecture/pki/pki-store.md -- daemon authority selection and downgrade recovery.
// Related: local_ca.go -- boot selection and recovery admission.

package hub

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	zepki "github.com/ze-software/ze/internal/component/pki"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	pluginmgr "github.com/ze-software/ze/internal/component/plugin/manager"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/zefs"
)

// VALIDATES: the selected CA verifies real TLS handshakes on the plugin and
// unnamed managed listeners, without reading or creating a second stored root.
func TestBootLocalCAOwnsPluginAndManagedTrust(t *testing.T) {
	t.Chdir(t.TempDir())
	source, expected := suppliedBootCA(t, "Operator CA")
	store := newTestStore(t)
	root, err := localCAForEarlyPlugins(source, store, nil)
	require.NoError(t, err)
	require.Equal(t, expected.Raw, root.Certificate().Raw)
	trust := x509.NewCertPool()
	trust.AddCert(expected)

	hubConfig := &zePlugin.HubConfig{Servers: []zePlugin.HubServerConfig{{
		Name: "hub", Host: "127.0.0.1", Secret: "local-test-plugin-secret-at-least-32-chars",
		Clients: map[string]string{"edge": "managed-test-client-secret-at-least-32-chars"},
	}}}
	acceptor, err := zePlugin.NewHubAcceptor(hubConfig, localCAAuthority(root), clock.RealClock{})
	require.NoError(t, err)
	t.Cleanup(acceptor.Stop)
	managed := startManagedServer(t.Context(), store, hubConfig, localCAAuthority(root), nil)
	require.NotNil(t, managed)
	t.Cleanup(managed.Stop)
	require.Len(t, managed.Addrs(), 1)
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: time.Second},
		Config:    &tls.Config{RootCAs: trust, MinVersion: tls.VersionTLS13},
	}
	for _, addr := range []string{acceptor.Addr().String(), managed.Addrs()[0].String()} {
		connection, err := dialer.DialContext(t.Context(), "tcp", addr)
		require.NoError(t, err)
		conn, ok := connection.(*tls.Conn)
		require.True(t, ok, "TLS dial returned %T", connection)
		chains := conn.ConnectionState().VerifiedChains
		require.NoError(t, conn.Close())
		require.NotEmpty(t, chains)
		require.Equal(t, expected.Raw, chains[0][len(chains[0])-1].Raw)
	}
	_, err = store.ReadFile(zefs.KeyCACert.Pattern)
	require.ErrorIs(t, err, fs.ErrNotExist)
}

// VALIDATES: the actual TLS leaf refuses the configured CA with a colliding
// subject. A standalone acceptor can stay down, while a fork remains refused.
func TestBootRejectsUnusableConfiguredLocalCA(t *testing.T) {
	source, _ := suppliedBootCA(t, "ze-plugin-hub")
	root, err := localCAForEarlyPlugins(source, nil, nil)
	require.NoError(t, err)
	mgr := pluginmgr.NewManager()
	t.Cleanup(func() { require.NoError(t, mgr.StopAll(t.Context())) })
	mgr.SetHubConfig(&zePlugin.HubConfig{Servers: []zePlugin.HubServerConfig{{
		Name: "hub", Host: "127.0.0.1", Secret: "local-test-plugin-secret-at-least-32-chars",
	}}})
	mgr.SetHubAuthority(localCAAuthority(root))
	var optionalFailure error
	mgr.SetHubAuthorityFailure(nil, func(err error) bool {
		optionalFailure = err
		return localCAIssuerRefused(err)
	})
	require.NoError(t, mgr.PrepareDeclaredTransport(nil))
	require.ErrorIs(t, optionalFailure, zepki.ErrIssueLeafNamesTheRoot)
	_, err = mgr.StartDeclared(t.Context(), []zePlugin.PluginConfig{{Name: "external", Run: "unused-after-refusal"}}, nil)
	require.ErrorIs(t, err, zepki.ErrIssueLeafNamesTheRoot)
	require.Nil(t, mgr.GetProcessManager())
}

const (
	bootCAEnvKey = "ze.pid.file"
	bootCACert   = "ca-cert.pem"
	bootCAKey    = "ca-key.pem"
)

// VALIDATES: recovery skips a newer history entry with another CA, admits the
// same verified pair at another location, and publishes only accepted input.
func TestDowngradeSkipsDifferentLocalCA(t *testing.T) {
	t.Chdir(t.TempDir())
	clearBootCAEnv(t)
	active, other, replica := privateBootCADir(t), privateBootCADir(t), privateBootCADir(t)
	early := createBootTestRoot(t, active)
	createBootTestRoot(t, other)
	for _, name := range []string{bootCACert, bootCAKey} {
		material, err := os.ReadFile(filepath.Join(active, name))
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(replica, name), material, 0o600))
	}
	future := bootCARollbackConfig(active, "original.pid", true)
	accepted := bootCARollbackConfig(replica, "accepted.pid", false)
	refused := bootCARollbackConfig(other, "refused.pid", false)
	store, path := newBootRecoveryFixture(t, future, accepted, refused)

	recovered, err := recoverBootConfig(store, path, future, nil, early)
	require.NoError(t, err)
	require.NotNil(t, recovered)
	require.Equal(t, replica, recovered.source.Description())
	require.Equal(t, early.Certificate().Raw, recovered.inspection.Root().Certificate().Raw)
	require.Empty(t, env.Get(bootCAEnvKey), "reading and promoting the accepted config must leave the daemon environment alone")
	zeconfig.PublishEnvironment(recovered.config.Tree)
	require.Equal(t, "accepted.pid", env.Get(bootCAEnvKey))
	current, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, recovered.data, current)
	require.Contains(t, string(current), replica)
	require.NotContains(t, string(current), other)
	versions, err := store.ListVersions(path)
	require.NoError(t, err)
	refusedVersions := 0
	for _, version := range versions {
		disk, readErr := store.ReadVersion(path, version.Stamp)
		require.NoError(t, readErr)
		if bytes.Equal(disk, refused) {
			refusedVersions++
		}
	}
	require.Equal(t, 1, refusedVersions, "recovery must leave only the existing refused version in history")
}

// VALIDATES: a broken original pair and a different candidate cannot change
// the source, version list, environment, or the surviving CA half. The same
// empty destination can recover once a full parse selected that candidate.
func TestDowngradeCARejectionLeavesBootInputsUntouched(t *testing.T) {
	for _, name := range []string{"different CA", "partial original", "same empty source"} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			clearBootCAEnv(t)
			original, candidate := privateBootCADir(t), privateBootCADir(t)
			switch name {
			case "different CA":
				createBootTestRoot(t, original)
				createBootTestRoot(t, candidate)
			case "partial original":
				require.NoError(t, os.WriteFile(filepath.Join(original, bootCACert), []byte("surviving test certificate"), 0o600))
			case "same empty source":
				candidate = original
			}
			future := bootCARollbackConfig(original, "original.pid", true)
			older := bootCARollbackConfig(candidate, "candidate.pid", false)
			store, path := newBootRecoveryFixture(t, future, older)
			before, err := store.ListVersions(path)
			require.NoError(t, err)

			recovered, err := recoverBootConfig(store, path, future, nil, nil)
			if name == "same empty source" {
				require.NoError(t, err)
				require.NotNil(t, recovered)
				require.Nil(t, recovered.inspection.Root())
				_, err = os.Stat(filepath.Join(original, bootCACert))
				require.ErrorIs(t, err, fs.ErrNotExist, "admission must not generate an authority")
				_, err = recovered.inspection.Activate()
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, "automatic configuration recovery")
			require.Nil(t, recovered)
			current, readErr := os.ReadFile(path)
			require.NoError(t, readErr)
			require.Equal(t, future, current)
			after, listErr := store.ListVersions(path)
			require.NoError(t, listErr)
			require.Equal(t, before, after)
			require.Empty(t, env.Get(bootCAEnvKey))
			if name == "partial original" {
				survivor, readErr := os.ReadFile(filepath.Join(original, bootCACert))
				require.NoError(t, readErr)
				require.Equal(t, "surviving test certificate", string(survivor))
				_, readErr = os.Stat(filepath.Join(original, bootCAKey))
				require.ErrorIs(t, readErr, fs.ErrNotExist)
			}
		})
	}
}

// VALIDATES: a startup that exhausts downgrade history reports recovery and
// preserves the file, history, and environment. An ordinary refusal still
// invokes the configuration callback.
func TestDowngradeHistoryExhaustionReportsRecoveryChoice(t *testing.T) {
	for _, tc := range []struct {
		name           string
		newer          bool
		invalidHistory bool
	}{
		{name: "empty history", newer: true},
		{name: "schema-invalid history", newer: true, invalidHistory: true},
		{name: "ordinary parse refusal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			clearBootCAEnv(t)
			dir := privateBootCADir(t)
			createBootTestRoot(t, dir)
			active := bootCARollbackConfig(dir, "original.pid", tc.newer)
			if !tc.newer {
				active = append(active, "set unknown-current-leaf value\n"...)
			}
			var history [][]byte
			if tc.invalidHistory {
				historical := bootCARollbackConfig(dir, "historical.pid", false)
				history = append(history, append(historical, "set unknown-historical-leaf value\n"...))
			}
			store, path := newBootRecoveryFixture(t, active, history...)
			before, err := store.ListVersions(path)
			require.NoError(t, err)
			previousStore := statestore.Store()
			statestore.SetStore(store)
			t.Cleanup(func() { statestore.SetStore(previousStore) })
			previousCallback := ConfigRefused
			var callbacks []error
			ConfigRefused = func(err error) { callbacks = append(callbacks, err) }
			t.Cleanup(func() { ConfigRefused = previousCallback })

			var exit int
			output := captureHubStderr(t, func() {
				exit = runYANGConfig(store, path, active, nil, 0, -1, false, false, "", false, "", "", false, nil)
			})
			require.Equal(t, 1, exit)
			if tc.newer {
				require.Empty(t, callbacks, "recovery failure must preserve the managed cache")
				require.Contains(t, output, "rollback history contains no configuration this Ze build can validate")
				require.Contains(t, output, "run the newer Ze binary or start Ze explicitly with a verified compatible configuration file")
				record, found, err := pluginserver.ReadLastStopFrom(store)
				require.NoError(t, err)
				require.True(t, found)
				require.Len(t, record.Entries, 1)
				require.Equal(t, "doctor-pki-ca-root-recovery", record.Entries[0].DiagnosticCode)
			} else {
				require.Len(t, callbacks, 1)
				require.ErrorContains(t, callbacks[0], "unknown-current-leaf")
				require.NotContains(t, output, "automatic configuration recovery")
			}
			current, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, active, current)
			after, err := store.ListVersions(path)
			require.NoError(t, err)
			require.Equal(t, before, after)
			require.Empty(t, env.Get(bootCAEnvKey))
		})
	}
}

// VALIDATES: a newer-stamped file cannot generate the CA it would give an
// early plugin, while an ordinary start can generate the selected pair.
func TestNewerStampWithEmptyLocalCARefusesBeforeFork(t *testing.T) {
	t.Chdir(t.TempDir())
	dir := privateBootCADir(t)
	future := bootCARollbackConfig(dir, "original.pid", true)
	root, err := localCAForEarlyPlugins(bootTestCASource(t, dir), nil, future)
	require.ErrorContains(t, err, "compatible configuration file")
	require.Nil(t, root)
	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, files)
	root, err = localCAForEarlyPlugins(bootTestCASource(t, dir), nil, bootCARollbackConfig(dir, "normal.pid", false))
	require.NoError(t, err)
	require.NotNil(t, root)
}

// VALIDATES: disk reload checks the boot declaration before applying its
// environment, then accepts a corrected declaration through the same loader.
func TestReloadRefusesLocalCAChangeBeforeApply(t *testing.T) {
	clearBootCAEnv(t)
	boot, other := t.TempDir(), t.TempDir()
	path := filepath.Join(t.TempDir(), "ze.conf")
	source := bootTestCASource(t, boot)
	write := func(location, pid string) {
		t.Helper()
		require.NoError(t, os.WriteFile(path, bootCARollbackConfig(location, pid, false), 0o600))
	}
	store := newTestFileStore(t, path)
	_, load := diskConfigLoaders(store, path, nil, nil, nil, source)
	write(other, "refused.pid")
	_, _, _, err := load()
	require.ErrorContains(t, err, "pki local-ca")
	require.ErrorContains(t, err, "restart")
	require.Empty(t, env.Get(bootCAEnvKey))

	write(boot, "accepted.pid")
	_, _, _, err = load()
	require.NoError(t, err)
	require.Equal(t, "accepted.pid", env.Get(bootCAEnvKey))
}

func clearBootCAEnv(t *testing.T) {
	t.Helper()
	prior := env.Get(bootCAEnvKey)
	require.NoError(t, env.Set(bootCAEnvKey, ""))
	t.Cleanup(func() { require.NoError(t, env.Set(bootCAEnvKey, prior)) })
}

func diskConfigLoadersForTest(t *testing.T, store storage.Storage, path string, started []zePlugin.PluginConfig) (
	pluginserver.ConfigLoader, func() (map[string]any, *zeconfig.Tree, []zePlugin.PluginConfig, error),
) {
	t.Helper()
	return diskConfigLoaders(store, path, nil, started, nil, defaultLocalCASourceForTest(t))
}

func defaultLocalCASourceForTest(t *testing.T) zepki.LocalCASource {
	t.Helper()
	source, err := zepki.ParseLocalCASource(nil)
	require.NoError(t, err)
	return source
}

func createBootTestRoot(t *testing.T, dir string) *zepki.Root {
	t.Helper()
	inspection, err := bootTestCASource(t, dir).Inspect(nil)
	require.NoError(t, err)
	root, err := inspection.Activate()
	require.NoError(t, err)
	return root
}

func privateBootCADir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "ca")
	require.NoError(t, os.Mkdir(dir, 0o700))
	return dir
}

func suppliedBootCA(t *testing.T, name string) (zepki.LocalCASource, *x509.Certificate) {
	t.Helper()
	dir := privateBootCADir(t)
	cert, key, certDER := issueCA(t, name, nil, nil)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, bootCACert),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER}), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, bootCAKey),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600))
	return bootTestCASource(t, dir), cert
}

func bootTestCASource(t *testing.T, dir string) zepki.LocalCASource {
	t.Helper()
	tree, err := zeconfig.ReadFirstPassSubtree(string(bootCARollbackConfig(dir, "", false)), "pki", "local-ca")
	require.NoError(t, err)
	source, err := zepki.ParseLocalCASource(tree)
	require.NoError(t, err)
	return source
}

func bootCARollbackConfig(dir, pid string, future bool) []byte {
	config := fmt.Sprintf("set pki local-ca type location\nset pki local-ca location %q\n", dir)
	if pid != "" {
		config += fmt.Sprintf("set environment daemon pid %q\n", pid)
	}
	if future {
		config = "# ze-schema: 99.01.41\n" + config + "set unknown-future-leaf value\n"
	}
	return []byte(config)
}

func newBootRecoveryFixture(t *testing.T, original []byte, history ...[]byte) (storage.Storage, string) {
	t.Helper()
	// A recovery is recorded for the process, and other tests read the record.
	t.Cleanup(clearDowngradeRecovery)
	path := filepath.Join(t.TempDir(), "ze.conf")
	require.NoError(t, os.WriteFile(path, original, 0o600))
	store := newTestFileStore(t, path)
	stamp := time.Now().Add(-time.Minute)
	for i, item := range history {
		require.NoError(t, store.WriteVersion(path, item, stamp.Add(time.Duration(i)*time.Second)))
	}
	return store, path
}
