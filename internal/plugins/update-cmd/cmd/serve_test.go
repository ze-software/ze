package cmd

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/updatesig"
)

func testGet(t *testing.T, url string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	return resp
}

const testServeVersion = "26.21.31"

// setupSignedServeBinary creates a temporary binary together with valid
// .statement and .statement.sig sidecars and points resolveUpdateServeBinary
// at it for the duration of t.
func setupSignedServeBinary(t *testing.T) (binPath string, pub updatesig.PublicKey) {
	t.Helper()
	dir := t.TempDir()
	binPath = filepath.Join(dir, "ze-test")
	payload := []byte("signed ze binary content for update serve tests " + testServeVersion)
	require.NoError(t, os.WriteFile(binPath, payload, 0o755))

	sum := sha256.Sum256(payload)
	var err error
	pub, priv, err := updatesig.GenerateKey()
	require.NoError(t, err)

	stmtBytes, err := json.Marshal(updatesig.BinaryStatement{
		Format:  updatesig.FormatBinary,
		Version: testServeVersion,
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
		Flavor:  updatesig.FlavorDistro,
		SHA256:  hex.EncodeToString(sum[:]),
		Size:    int64(len(payload)),
		Issued:  time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC),
	})
	require.NoError(t, err)
	sigBytes, err := updatesig.Sign(stmtBytes, updatesig.NamespaceBinary, priv)
	require.NoError(t, err)

	require.NoError(t, os.WriteFile(binPath+".statement", stmtBytes, 0o644))
	require.NoError(t, os.WriteFile(binPath+".statement.sig", sigBytes, 0o644))

	prev := resolveUpdateServeBinary
	resolveUpdateServeBinary = func() (string, error) { return binPath, nil }
	t.Cleanup(func() { resolveUpdateServeBinary = prev })
	return binPath, pub
}

func TestComputeBinaryHash(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "testbin")
	content := []byte("test binary content for hashing")
	require.NoError(t, os.WriteFile(path, content, 0o755))

	got, err := computeBinaryHash(path)
	require.NoError(t, err)

	expected := sha256.Sum256(content)
	assert.Equal(t, hex.EncodeToString(expected[:]), got)
}

func TestComputeBinaryHashMissing(t *testing.T) {
	_, err := computeBinaryHash("/nonexistent/path/binary")
	assert.Error(t, err)
}

func TestUpdateServeEnhancedManifest(t *testing.T) {
	binPath, pub := setupSignedServeBinary(t)
	content, err := newUpdateServeContentForPath(binPath)
	require.NoError(t, err)

	ts := httptest.NewServer(content.handler(func() bool { return false }))
	defer ts.Close()

	resp := testGet(t, ts.URL+"/version.json")
	defer resp.Body.Close() //nolint:errcheck // test cleanup

	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "application/json", resp.Header.Get("Content-Type"))

	var m updatesig.BinaryManifest
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&m))
	assert.False(t, m.Paused)

	stmtBytes, err := base64.StdEncoding.DecodeString(m.Statement)
	require.NoError(t, err)
	verified, err := updatesig.VerifyBinary(stmtBytes, []byte(m.Signature), []updatesig.PublicKey{pub})
	require.NoError(t, err)
	assert.Equal(t, testServeVersion, verified.Statement.Version)
	assert.Equal(t, content.binaryHash, verified.Statement.SHA256)
}

func TestUpdateServePauseFile(t *testing.T) {
	binPath, _ := setupSignedServeBinary(t)
	content, err := newUpdateServeContentForPath(binPath)
	require.NoError(t, err)

	var (
		pauseMu      sync.RWMutex
		signalPaused bool
	)
	ts := httptest.NewServer(content.handler(func() bool {
		pauseMu.RLock()
		defer pauseMu.RUnlock()
		return signalPaused
	}))
	defer ts.Close()

	fetchPaused := func() bool {
		resp := testGet(t, ts.URL+"/version.json")
		defer resp.Body.Close() //nolint:errcheck // test cleanup
		var m updatesig.BinaryManifest
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&m))
		return m.Paused
	}

	assert.False(t, fetchPaused(), "should not be paused initially")

	pauseFile := filepath.Join(filepath.Dir(binPath), "update-paused")
	require.NoError(t, os.WriteFile(pauseFile, nil, 0o644))
	assert.True(t, fetchPaused(), "should be paused with pause file")

	require.NoError(t, os.Remove(pauseFile))
	assert.False(t, fetchPaused(), "should resume after pause file removed")

	pauseMu.Lock()
	signalPaused = true
	pauseMu.Unlock()
	assert.True(t, fetchPaused(), "should be paused via signal flag")
}

func TestUpdateServeChecksumEndpoint(t *testing.T) {
	binPath, _ := setupSignedServeBinary(t)
	content, err := newUpdateServeContentForPath(binPath)
	require.NoError(t, err)

	ts := httptest.NewServer(content.handler(func() bool { return false }))
	defer ts.Close()

	resp := testGet(t, ts.URL+content.archPath+"/sha256")
	defer resp.Body.Close() //nolint:errcheck // test cleanup

	assert.Equal(t, "text/plain", resp.Header.Get("Content-Type"))

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Contains(t, string(body), content.binaryHash)
}

func TestUpdateServeBackwardCompat(t *testing.T) {
	m := updatesig.BinaryManifest{
		Statement: "c3RhdGVtZW50",
		Signature: "-----BEGIN SSH SIGNATURE-----\n-----END SSH SIGNATURE-----\n",
		Paused:    false,
	}

	data, err := json.Marshal(m)
	require.NoError(t, err)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(data, &raw))

	_, hasStmt := raw["statement"]
	assert.True(t, hasStmt, "manifest must contain 'statement' field")
	_, hasSig := raw["signature"]
	assert.True(t, hasSig, "manifest must contain 'signature' field")
	_, hasLegacyVer := raw["version"]
	assert.False(t, hasLegacyVer, "signed manifest must not emit legacy unsigned top-level 'version'")
}

func TestServeManifestPausedOmittedWhenFalse(t *testing.T) {
	m := updatesig.BinaryManifest{
		Statement: "c3RhdGVtZW50",
		Signature: "-----BEGIN SSH SIGNATURE-----\n-----END SSH SIGNATURE-----\n",
		Paused:    false,
	}

	data, err := json.Marshal(m)
	require.NoError(t, err)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(data, &raw))
	_, hasPaused := raw["paused"]
	assert.False(t, hasPaused, "paused should be omitted when false (omitempty)")
}

// VALIDATES: AC-14 -- update serve refuses to start when .statement,
// .statement.sig, or both are missing beside the served binary, returning an
// operator error naming the missing file(s) and `ze appliance sign binary`
// without opening an HTTP listener or registering an OnStop hook.
// PREVENTS: update serve synthesizing an unsigned manifest or leaking a
// listener when sidecar signature files are absent.
func TestServeRefusesWithoutStatement(t *testing.T) {
	cases := []struct {
		name        string
		removeStmt  bool
		removeSig   bool
		wantMissing []string
	}{
		{
			name:        "both sidecars missing",
			removeStmt:  true,
			removeSig:   true,
			wantMissing: []string{".statement", ".statement.sig"},
		},
		{
			name:        "only statement missing",
			removeStmt:  true,
			wantMissing: []string{".statement"},
		},
		{
			name:        "only signature missing",
			removeSig:   true,
			wantMissing: []string{".statement.sig"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			binPath, _ := setupSignedServeBinary(t)
			if tc.removeStmt {
				require.NoError(t, os.Remove(binPath+".statement"))
			}
			if tc.removeSig {
				require.NoError(t, os.Remove(binPath+".statement.sig"))
			}

			var onStopCalled atomic.Bool
			var owner updateServeOwner
			_, err := owner.start(t.Context(), "127.0.0.1:0", "", func(func() error) (func(), error) {
				onStopCalled.Store(true)
				return func() {}, nil
			})
			require.Error(t, err, "update serve must refuse to start without signed sidecars")
			assert.False(t, onStopCalled.Load(), "OnStop must not be called when sidecars are missing")
			assert.Nil(t, owner.running, "no listener may be opened when sidecars are missing")

			var opErr *opererr.Error
			require.True(t, errors.As(err, &opErr), "refusal must be *opererr.Error, got %T: %v", err, err)
			for _, sub := range tc.wantMissing {
				assert.Contains(t, opErr.Problem(), sub)
			}
			assert.Contains(t, opErr.Fix(), "ze appliance sign binary")
		})
	}
}

// updateServeFrame is the frame of the one goroutine an update server under
// the daemon runs.
const updateServeFrame = "(*updateServeListener).serve"

// updateServeGoroutines counts the goroutines inside updateServeFrame.
func updateServeGoroutines() int {
	buf := make([]byte, 1<<20)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			return strings.Count(string(buf[:n]), updateServeFrame)
		}
		buf = make([]byte, 2*len(buf))
	}
}

// TestUpdateServeLifecycle proves the daemon form of `update serve` (AC-16):
// start answers the address it listens on, the server answers /version.json
// there, pause toggles the pause that manifest reports, a second start and a
// pause or stop with no server are refused with the command that fixes it,
// and stop ends the listener and returns only after the server's goroutine
// ended. Method: drive the owner the daemon handlers call, on 127.0.0.1:0,
// with an HTTP client; read the goroutine's end from its done channel at the
// moment stop returns, and count its frame in a full stack dump.
func TestUpdateServeLifecycle(t *testing.T) {
	_, pub := setupSignedServeBinary(t)
	var owner updateServeOwner
	daemon := testDaemon(t)
	before := updateServeGoroutines()

	started, err := owner.start(t.Context(), "127.0.0.1:0", "", daemon.OnStop)
	require.NoError(t, err)
	require.NotEqual(t, "127.0.0.1:0", started.Listen, "start must answer the bound address")
	assert.False(t, started.Paused)

	fetch := func() updatesig.BinaryManifest {
		resp := testGet(t, "http://"+started.Listen+"/version.json")
		defer resp.Body.Close() //nolint:errcheck // test cleanup
		require.Equal(t, http.StatusOK, resp.StatusCode)
		var m updatesig.BinaryManifest
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&m))
		return m
	}
	m := fetch()
	assert.NotEmpty(t, m.Statement)
	assert.NotEmpty(t, m.Signature)
	assert.False(t, m.Paused)
	stmtBytes, err := base64.StdEncoding.DecodeString(m.Statement)
	require.NoError(t, err)
	verified, err := updatesig.VerifyBinary(stmtBytes, []byte(m.Signature), []updatesig.PublicKey{pub})
	require.NoError(t, err)
	assert.Equal(t, testServeVersion, verified.Statement.Version)

	_, err = owner.start(t.Context(), "127.0.0.1:0", "", daemon.OnStop)
	require.Error(t, err, "a second start must be refused")
	assert.Contains(t, err.Error(), started.Listen)
	assert.Contains(t, err.Error(), "'update serve stop'")

	paused, err := owner.pause()
	require.NoError(t, err)
	assert.True(t, paused.Paused)
	assert.True(t, fetch().Paused, "pause must reach the manifest")
	resumed, err := owner.pause()
	require.NoError(t, err)
	assert.False(t, resumed.Paused)
	assert.False(t, fetch().Paused, "a second pause must resume")

	running := owner.running
	stopped, err := owner.stop()
	require.NoError(t, err)
	select {
	case <-running.done:
	default:
		t.Fatal("stop returned while the server's goroutine was still running")
	}
	assert.True(t, stopped.Stopped)
	assert.Equal(t, started.Listen, stopped.Listen)

	deadline := time.Now().Add(time.Second)
	for updateServeGoroutines() > before && time.Now().Before(deadline) {
		runtime.Gosched()
	}
	assert.Equal(t, before, updateServeGoroutines(), "no server goroutine may outlive stop")

	var dialer net.Dialer
	conn, dialErr := dialer.DialContext(t.Context(), "tcp", started.Listen)
	if dialErr == nil {
		conn.Close() //nolint:errcheck // test cleanup
		t.Fatal("the listener must be closed after stop")
	}

	_, err = owner.stop()
	require.ErrorIs(t, err, errNoUpdateServer)
	_, err = owner.pause()
	require.ErrorIs(t, err, errNoUpdateServer)
	assert.Contains(t, errNoUpdateServer.Error(), "'update serve start'")

	restarted, err := owner.start(t.Context(), "127.0.0.1:0", "", daemon.OnStop)
	require.NoError(t, err, "a stopped server must leave room for a new start")
	_, err = owner.stop()
	require.NoError(t, err)
	assert.NotEmpty(t, restarted.Listen)
}

// testDaemon answers a plugin server standing in for the daemon's, whose Stop
// is the call the daemon's ordered shutdown makes (cmd/ze/hub, apiServer.Stop).
func testDaemon(t *testing.T) *pluginserver.Server {
	t.Helper()
	daemon, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(daemon.Stop)
	return daemon
}

// assertUpdateServeGone fails unless nothing answers on addr and no server
// goroutine is left beyond before.
func assertUpdateServeGone(t *testing.T, addr string, before int) {
	t.Helper()
	assert.Equal(t, before, updateServeGoroutines(), "no server goroutine may outlive the daemon")
	var dialer net.Dialer
	conn, err := dialer.DialContext(t.Context(), "tcp", addr)
	if err == nil {
		conn.Close() //nolint:errcheck // test cleanup
		t.Fatal("the listener must be closed once the daemon stopped")
	}
}

// TestUpdateServeEndsWithDaemonStop proves the update server's lifetime is
// bounded by the daemon's: the daemon's Stop ends a running server, closes its
// listener and returns only after the server's goroutine ended; an operator's
// stop first leaves the daemon's Stop nothing to do; and a daemon already
// stopping refuses a new start, so no server outlives it. Method: drive the
// owner with a real plugin server's OnStop, call that server's Stop (the
// daemon's shutdown call), then read the done channel at the moment Stop
// returns, count the goroutine's frame, and dial the address.
func TestUpdateServeEndsWithDaemonStop(t *testing.T) {
	setupSignedServeBinary(t)
	before := updateServeGoroutines()

	t.Run("daemon stop ends a running server", func(t *testing.T) {
		var owner updateServeOwner
		daemon := testDaemon(t)
		started, err := owner.start(t.Context(), "127.0.0.1:0", "", daemon.OnStop)
		require.NoError(t, err)
		resp := testGet(t, "http://"+started.Listen+"/version.json")
		resp.Body.Close() //nolint:errcheck // test cleanup
		require.Equal(t, http.StatusOK, resp.StatusCode)

		running := owner.running
		daemon.Stop()
		select {
		case <-running.done:
		default:
			t.Fatal("the daemon's Stop returned while the server's goroutine was still running")
		}
		assertUpdateServeGone(t, started.Listen, before)
		_, err = owner.stop()
		require.ErrorIs(t, err, errNoUpdateServer, "the daemon's stop must clear the running server")
	})

	t.Run("operator stop first leaves the daemon nothing to end", func(t *testing.T) {
		var owner updateServeOwner
		daemon := testDaemon(t)
		started, err := owner.start(t.Context(), "127.0.0.1:0", "", daemon.OnStop)
		require.NoError(t, err)
		_, err = owner.stop()
		require.NoError(t, err)
		restarted, err := owner.start(t.Context(), "127.0.0.1:0", "", daemon.OnStop)
		require.NoError(t, err)

		daemon.Stop()
		assertUpdateServeGone(t, started.Listen, before)
		assertUpdateServeGone(t, restarted.Listen, before)
	})

	t.Run("a stopping daemon refuses a start", func(t *testing.T) {
		var owner updateServeOwner
		daemon := testDaemon(t)
		daemon.Stop()
		_, err := owner.start(t.Context(), "127.0.0.1:0", "", daemon.OnStop)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "the daemon is stopping")
		assert.Nil(t, owner.running, "a refused start must leave no server")
		assert.Equal(t, before, updateServeGoroutines())
	})
}

// TestUpdateServeStartNeedsADaemon proves the daemon handler refuses a start
// no daemon server dispatched, naming both routes that work, rather than
// starting a server nothing would stop.
func TestUpdateServeStartNeedsADaemon(t *testing.T) {
	resp, err := handleUpdateServeStart(&plugindispatch.CommandContext{}, command.ValidatedArgs{})
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "update serve start")
	assert.Contains(t, resp.Error, "ze update serve --listen")
	assert.Nil(t, updateServer.running)
}

// TestUpdateServeStatus proves `update serve` through the daemon answers the
// status of the daemon's update server as data: not running before a start,
// running with the bound address after it, paused after a pause, and not
// running once stopped. Method: call the daemon handler for the exact path
// around the owner's own start, pause and stop on the daemon's one server,
// and read the Data each answer carries.
func TestUpdateServeStatus(t *testing.T) {
	setupSignedServeBinary(t)
	status := func() updateServeStatus {
		t.Helper()
		resp, err := handleUpdateServe(nil, commandtest.Args())
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status)
		st, ok := resp.Data.(updateServeStatus)
		require.True(t, ok, "update serve must answer its status as data, got %T", resp.Data)
		return st
	}

	require.Nil(t, updateServer.running, "the test needs the daemon's server stopped")
	before := status()
	assert.False(t, before.Running, "before a start no server runs")
	assert.Empty(t, before.Listen)

	daemon := testDaemon(t)
	started, err := updateServer.start(t.Context(), "127.0.0.1:0", "", daemon.OnStop)
	require.NoError(t, err)
	t.Cleanup(func() {
		updateServer.stop() //nolint:errcheck // the test stops it first; this only covers a failed assertion
	})

	running := status()
	assert.True(t, running.Running, "after start the server runs")
	assert.Equal(t, started.Listen, running.Listen, "status names the bound address")
	assert.False(t, running.Paused)

	_, err = updateServer.pause()
	require.NoError(t, err)
	paused := status()
	assert.True(t, paused.Running)
	assert.True(t, paused.Paused, "status reports the pause")

	_, err = updateServer.stop()
	require.NoError(t, err)
	stopped := status()
	assert.False(t, stopped.Running, "after stop no server runs")
	assert.Empty(t, stopped.Listen)
}

func setupSignedServeArchive(t *testing.T, archivePath string, payload []byte) (pub updatesig.PublicKey) {
	t.Helper()
	require.NoError(t, os.WriteFile(archivePath, payload, 0o644))

	sum := sha256.Sum256(payload)
	var err error
	pub, priv, err := updatesig.GenerateKey()
	require.NoError(t, err)

	stmtBytes, err := json.Marshal(updatesig.BinaryStatement{
		Format:  updatesig.FormatBinary,
		Version: testServeVersion,
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
		Flavor:  updatesig.FlavorDistro,
		SHA256:  hex.EncodeToString(sum[:]),
		Size:    int64(len(payload)),
		Issued:  time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC),
	})
	require.NoError(t, err)
	sigBytes, err := updatesig.Sign(stmtBytes, updatesig.NamespaceBinary, priv)
	require.NoError(t, err)

	require.NoError(t, os.WriteFile(archivePath+".statement", stmtBytes, 0o644))
	require.NoError(t, os.WriteFile(archivePath+".statement.sig", sigBytes, 0o644))
	return pub
}

// VALIDATES: Phase 7 of spec-release-build -- `ze update serve --archive <path>`
// and daemon `update serve start archive <path>` validate <archive>.statement,
// <archive>.statement.sig, and SHA-256 before listening, serve the signed
// manifest at /version.json, and serve the release .tar.gz archive with
// application/gzip content type and attachment filename at /<os>/<arch>.
// PREVENTS: update serve only serving its own single binary and failing to
// publish signed release archives for versioned installs.
func TestUpdateServeArchiveExplicit(t *testing.T) {
	dir := t.TempDir()
	archiveName := "ze_" + testServeVersion + "_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz"
	archivePath := filepath.Join(dir, archiveName)
	archiveBytes := []byte("signed release tar.gz payload for update serve test")
	pub := setupSignedServeArchive(t, archivePath, archiveBytes)

	var owner updateServeOwner
	daemon := testDaemon(t)
	started, err := owner.start(t.Context(), "127.0.0.1:0", archivePath, daemon.OnStop)
	require.NoError(t, err)
	t.Cleanup(func() {
		owner.stop() //nolint:errcheck // best-effort cleanup
	})

	manifestResp := testGet(t, "http://"+started.Listen+"/version.json")
	defer manifestResp.Body.Close() //nolint:errcheck // test cleanup
	require.Equal(t, http.StatusOK, manifestResp.StatusCode)

	var m updatesig.BinaryManifest
	require.NoError(t, json.NewDecoder(manifestResp.Body).Decode(&m))
	stmtBytes, err := base64.StdEncoding.DecodeString(m.Statement)
	require.NoError(t, err)
	verified, err := updatesig.VerifyBinary(stmtBytes, []byte(m.Signature), []updatesig.PublicKey{pub})
	require.NoError(t, err)
	assert.Equal(t, testServeVersion, verified.Statement.Version)

	archURL := "http://" + started.Listen + "/" + runtime.GOOS + "/" + runtime.GOARCH
	dlResp := testGet(t, archURL)
	defer dlResp.Body.Close() //nolint:errcheck // test cleanup
	require.Equal(t, http.StatusOK, dlResp.StatusCode)
	assert.Equal(t, "application/gzip", dlResp.Header.Get("Content-Type"))
	assert.Contains(t, dlResp.Header.Get("Content-Disposition"), archiveName)

	gotBody, err := io.ReadAll(dlResp.Body)
	require.NoError(t, err)
	assert.Equal(t, archiveBytes, gotBody)

	shaResp := testGet(t, archURL+"/sha256")
	defer shaResp.Body.Close() //nolint:errcheck // test cleanup
	shaBody, err := io.ReadAll(shaResp.Body)
	require.NoError(t, err)
	assert.Equal(t, verified.Statement.SHA256, strings.TrimSpace(string(shaBody)))
}

// VALIDATES: Phase 7 of spec-release-build -- when <exec>.tar.gz and its signed
// sidecars exist beside the running binary, update serve discovers and serves
// that release archive automatically.
// PREVENTS: update serve ignoring a colocated release archive when --archive is
// omitted.
func TestUpdateServeArchiveDiscovery(t *testing.T) {
	dir := t.TempDir()
	binPath := filepath.Join(dir, "ze-test")
	require.NoError(t, os.WriteFile(binPath, []byte("plain binary"), 0o755))

	archivePath := binPath + ".tar.gz"
	archiveBytes := []byte("discovered release archive bytes")
	setupSignedServeArchive(t, archivePath, archiveBytes)

	prev := resolveUpdateServeBinary
	resolveUpdateServeBinary = func() (string, error) { return binPath, nil }
	t.Cleanup(func() { resolveUpdateServeBinary = prev })

	content, err := newUpdateServeContent()
	require.NoError(t, err)
	assert.True(t, content.isArchive)
	assert.Equal(t, archivePath, content.execPath)
}

// VALIDATES: Phase 7 of spec-release-build -- update serve refuses an explicit
// --archive path when the archive file is missing, when either signed sidecar
// is absent, or when the archive bytes do not match the signed statement SHA-256,
// returning an *opererr.Error before opening a listener.
// PREVENTS: update serve binding a port over a missing, unsigned, or tampered
// release archive.
func TestUpdateServeArchiveRefusesMissingOrTampered(t *testing.T) {
	t.Run("missing archive file", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "does-not-exist.tar.gz")
		_, err := newUpdateServeContentForArchive(missing)
		require.Error(t, err)
		var opErr *opererr.Error
		require.True(t, errors.As(err, &opErr))
		assert.Contains(t, opErr.Problem(), missing)
	})

	t.Run("missing sidecars for archive", func(t *testing.T) {
		archivePath := filepath.Join(t.TempDir(), "ze_26.49.41_linux_amd64.tar.gz")
		require.NoError(t, os.WriteFile(archivePath, []byte("unsigned archive"), 0o644))
		_, err := newUpdateServeContentForArchive(archivePath)
		require.Error(t, err)
		var opErr *opererr.Error
		require.True(t, errors.As(err, &opErr))
		assert.Contains(t, opErr.Problem(), ".statement")
		assert.Contains(t, opErr.Fix(), "ze appliance sign binary")
	})

	t.Run("tampered archive digest mismatch", func(t *testing.T) {
		archivePath := filepath.Join(t.TempDir(), "ze_26.49.41_linux_amd64.tar.gz")
		setupSignedServeArchive(t, archivePath, []byte("original signed archive"))
		require.NoError(t, os.WriteFile(archivePath, []byte("tampered archive bytes"), 0o644))
		_, err := newUpdateServeContentForArchive(archivePath)
		require.Error(t, err)
		var opErr *opererr.Error
		require.True(t, errors.As(err, &opErr))
		assert.Contains(t, opErr.Problem(), "digest does not match")
	})
}

// TestUpdateServeListenAddressRules proves AC-33 for both CLI and daemon forms:
// empty host, IPv4, IPv6, and localhost are accepted (with localhost binding
// 127.0.0.1 under EnforceNoResolvConf without consulting Go's resolver), while
// any other hostname is refused before opening a socket with the exact Section 3
// problem, why, and CLI or daemon fix line preserving the operator's port.
//
// VALIDATES: spec-names-never-through-resolv-conf AC-33 -- update serve refuses
// hostnames other than localhost and binds localhost without Go's resolver.
// PREVENTS: update serve calling net.DefaultResolver for a listen address or
// opening a socket before refusing a hostname.
func TestUpdateServeListenAddressRules(t *testing.T) {
	restore := network.EnforceNoResolvConf()
	t.Cleanup(restore)

	for _, addr := range []string{":8080", "127.0.0.1:8080", "192.0.2.1:9090", "[::1]:8080", "[2001:db8::1]:8080", "localhost:8080", "LOCALHOST:8080"} {
		t.Run("valid_"+addr, func(t *testing.T) {
			assert.NoError(t, validateUpdateServeListenFor(addr, false))
			assert.NoError(t, validateUpdateServeListenFor(addr, true))
		})
	}

	t.Run("cli refuses hostname with exact Section 3 message", func(t *testing.T) {
		err := validateUpdateServeListen("router1.example.net:8080")
		require.Error(t, err)
		opErr, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected *opererr.Error, got %T", err)
		assert.Equal(t, `update serve cannot listen on the name "router1.example.net"`, opErr.Problem())
		assert.Equal(t, "a listener opens an address of this machine, and Ze looks up no name for it", opErr.Why())
		assert.Equal(t, "ze update serve --listen 192.0.2.1:8080", opErr.Fix())
	})

	t.Run("daemon refuses hostname before opening socket with exact Section 3 message", func(t *testing.T) {
		var onStopCalled atomic.Bool
		var owner updateServeOwner
		_, err := owner.start(t.Context(), "router1.example.net:9090", "", func(func() error) (func(), error) {
			onStopCalled.Store(true)
			return func() {}, nil
		})
		require.Error(t, err)
		assert.False(t, onStopCalled.Load(), "OnStop must not be called when hostname is refused")
		assert.Nil(t, owner.running, "no listener may be opened when hostname is refused")

		opErr, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected *opererr.Error, got %T", err)
		assert.Equal(t, `update serve cannot listen on the name "router1.example.net"`, opErr.Problem())
		assert.Equal(t, "a listener opens an address of this machine, and Ze looks up no name for it", opErr.Why())
		assert.Equal(t, "update serve start listen 192.0.2.1:9090", opErr.Fix())
	})

	t.Run("daemon localhost binds 127.0.0.1 without Go resolver", func(t *testing.T) {
		setupSignedServeBinary(t)
		var owner updateServeOwner
		daemon := testDaemon(t)

		started, err := owner.start(t.Context(), "localhost:0", "", daemon.OnStop)
		require.NoError(t, err)
		t.Cleanup(func() {
			owner.stop() //nolint:errcheck // best-effort cleanup
		})

		host, _, splitErr := net.SplitHostPort(started.Listen)
		require.NoError(t, splitErr)
		assert.Equal(t, "127.0.0.1", host)
	})
}
