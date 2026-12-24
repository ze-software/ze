// Design: docs/architecture/diagnostics/crash-capture.md -- crashlog syslog source-address enforcement
// Related: crashlog.go -- Init, writeSyslogCrash
// Related: seed.go -- InitSeed
// Related: stderr.go -- dialCrashSyslog, redirectStderr, relayStderr

package crashlog

import (
	"bytes"
	"log/syslog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/env"
)

// VALIDATES: AC-32 -- crashlog relay and panic paths dial host syslog
// destinations through the shared UDP helper with ze.log.source-address,
// open no socket when the source is absent/unspecified/invalid/listener (writing
// one line naming ze.log.source-address to real stderr and keeping stderr and
// the crash file intact), open no socket for stdout/stderr/syslog destinations,
// and work for both Init and InitSeed.
// PREVENTS: crashlog opening UDP sockets with an OS-chosen source address or
// losing real stderr / crash records when syslog cannot be dialed.
func TestCrashlogSyslogSource(t *testing.T) {
	t.Run("unusable source opens no socket and warns once naming ze.log.source-address", func(t *testing.T) {
		listener, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
		require.NoError(t, err)
		t.Cleanup(func() { _ = listener.Close() })

		for _, rawSrc := range []string{"", "0.0.0.0", "::", "::0", "::ffff:0:0", "not-an-ip", "listener"} {
			t.Run("src="+rawSrc, func(t *testing.T) {
				var warn bytes.Buffer
				w := dialCrashSyslog(listener.LocalAddr().String(), rawSrc, syslog.LOG_WARNING|syslog.LOG_DAEMON, &warn)
				require.Nil(t, w, "must open no socket for source %q", rawSrc)
				assert.Contains(t, warn.String(), "ze.log.source-address")
				assert.Equal(t, 1, strings.Count(warn.String(), "\n"), "must emit exactly one warning line")

				writeSyslogCrash(listener.LocalAddr().String(), rawSrc, "PANIC: boom")

				require.NoError(t, listener.SetReadDeadline(time.Now().Add(50*time.Millisecond)))
				var buf [128]byte
				_, _, readErr := listener.ReadFrom(buf[:])
				var netErr net.Error
				require.ErrorAs(t, readErr, &netErr)
				assert.True(t, netErr.Timeout(), "no datagram may reach collector for source %q", rawSrc)
			})
		}
	})

	t.Run("stdout stderr syslog and empty destinations open no socket", func(t *testing.T) {
		for _, dest := range []string{"", "stdout", "stderr", "syslog"} {
			var warn bytes.Buffer
			w := dialCrashSyslog(dest, "", syslog.LOG_WARNING|syslog.LOG_DAEMON, &warn)
			assert.Nil(t, w)
			assert.Empty(t, warn.String())
			writeSyslogCrash(dest, "", "PANIC: boom")
		}
	})

	t.Run("relay and panic deliver from configured source", func(t *testing.T) {
		listener, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
		require.NoError(t, err)
		t.Cleanup(func() { _ = listener.Close() })

		var warn bytes.Buffer
		w := dialCrashSyslog(listener.LocalAddr().String(), "127.0.0.1", syslog.LOG_WARNING|syslog.LOG_DAEMON, &warn)
		require.NotNil(t, w)
		assert.Empty(t, warn.String())
		t.Cleanup(func() { _ = w.Close() })

		var realStderr bytes.Buffer
		_, _, relayErr := relayStderr(strings.NewReader("relay-line\n"), &realStderr, w)
		require.NoError(t, relayErr)
		assert.Equal(t, "relay-line\n", realStderr.String())

		require.NoError(t, listener.SetReadDeadline(time.Now().Add(5*time.Second)))
		buf := make([]byte, 2048)
		n, remote, readErr := listener.ReadFrom(buf)
		require.NoError(t, readErr)
		udpRemote, ok := remote.(*net.UDPAddr)
		require.True(t, ok)
		assert.Equal(t, "127.0.0.1", udpRemote.IP.String())
		assert.Contains(t, string(buf[:n]), "relay-line")

		writeSyslogCrash(listener.LocalAddr().String(), "127.0.0.1", "PANIC: crash-line")
		n, remote, readErr = listener.ReadFrom(buf)
		require.NoError(t, readErr)
		udpRemote, ok = remote.(*net.UDPAddr)
		require.True(t, ok)
		assert.Equal(t, "127.0.0.1", udpRemote.IP.String())
		assert.Contains(t, string(buf[:n]), "PANIC: crash-line")
	})

	t.Run("InitSeed reads ze.log.source-address and preserves real stderr and crash file", func(t *testing.T) {
		listener, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
		require.NoError(t, err)
		t.Cleanup(func() { _ = listener.Close() })

		dir := t.TempDir()
		root, err := os.OpenRoot(dir)
		require.NoError(t, err)
		t.Cleanup(func() { _ = root.Close() })

		oldStderr := os.Stderr
		realR, realW, err := os.Pipe()
		require.NoError(t, err)
		os.Stderr = realW

		prevOrig := origStderr
		prevPipeW := pipeW
		prevDone := readerDone
		prevAddr := syslogAddr
		prevSource := syslogSource
		prevSeed := seedCrash
		initOnce = sync.Once{}
		flushOnce = sync.Once{}
		t.Cleanup(func() {
			os.Stderr = oldStderr
			origStderr = prevOrig
			pipeW = prevPipeW
			readerDone = prevDone
			syslogAddr = prevAddr
			syslogSource = prevSource
			seedCrash = prevSeed
			initOnce = sync.Once{}
			flushOnce = sync.Once{}
			_ = realR.Close()
		})

		t.Setenv("ze.log.destination", listener.LocalAddr().String())
		t.Setenv("ze.log.source-address", "")
		env.ResetCache()
		t.Cleanup(env.ResetCache)

		capSeed, err := InitSeed(root)
		require.NoError(t, err)
		assert.Empty(t, syslogSource)
		_, err = os.Stderr.WriteString("kept-on-real-stderr\n")
		require.NoError(t, err)
		require.NoError(t, capSeed.Close())
		require.NoError(t, realW.Close())

		var captured bytes.Buffer
		_, err = captured.ReadFrom(realR)
		require.NoError(t, err)
		assert.Contains(t, captured.String(), "ze.log.source-address")
		assert.Contains(t, captured.String(), "kept-on-real-stderr")

		// Verify crash file still writes even with no syslog socket.
		writeCrashFile(dir, 5, "=== Ze Crash Report ===\nkept-in-crash-file\n")
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		var foundCrash bool
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), crashFilePrefix) {
				data, readErr := os.ReadFile(filepath.Join(dir, entry.Name()))
				require.NoError(t, readErr)
				assert.Contains(t, string(data), "kept-in-crash-file")
				foundCrash = true
			}
		}
		assert.True(t, foundCrash, "crash file must be written when syslog source is missing")

		// Confirm collector received nothing.
		require.NoError(t, listener.SetReadDeadline(time.Now().Add(50*time.Millisecond)))
		var buf [128]byte
		_, _, readErr := listener.ReadFrom(buf[:])
		var netErr net.Error
		require.ErrorAs(t, readErr, &netErr)
		assert.True(t, netErr.Timeout())
	})
}
